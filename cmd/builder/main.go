package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"clash-rules-cn/internal/artifacts"
	"clash-rules-cn/internal/config"
	"clash-rules-cn/internal/fetcher"
	"clash-rules-cn/internal/merger"
	"clash-rules-cn/internal/parser"
	"clash-rules-cn/internal/types"
	"clash-rules-cn/internal/writer"
	loontemplate "clash-rules-cn/templates/loon"
)

// maxFailRatio 允许失败的上游数据源比例。
// 此前单个源拉取/解析失败只打印日志并 continue，进程仍以 0 退出，
// 会静默产出残缺规则并照常发布到 rules 分支与 Release。
const maxFailRatio = 0.2

func main() {
	log.Println("开始构建 Clash / Loon 规则...")

	// 加载配置
	cfg, err := config.Load("sources.yaml")
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}

	// 创建 fetcher
	f := fetcher.New(3)

	// 收集需要拉取的 URL
	urls := make(map[string]string)
	for name, source := range cfg.Upstream {
		if source.Parser != "static" {
			urls[name] = source.URL
		}
	}

	// 并发拉取所有数据
	log.Printf("正在拉取 %d 个数据源...", len(urls))
	results := f.FetchAll(urls)

	// 收集拉取结果
	fetchResults := make(map[string][]byte)
	failed := 0
	for result := range results {
		if result.Error != nil {
			log.Printf("拉取 %s 失败: %v", result.Name, result.Error)
			failed++
			continue
		}
		fetchResults[result.Name] = result.Content
		log.Printf("拉取 %s 成功", result.Name)
	}

	// 解析所有数据
	log.Println("正在解析数据...")
	parsedData := make(map[string][]types.Entry)

	for name, source := range cfg.Upstream {
		var entries []types.Entry
		var err error

		if source.Parser == "static" {
			// 静态数据直接解析
			entries = parser.ParseStatic(source.Entries)
		} else {
			// 从拉取结果中获取数据
			data, exists := fetchResults[name]
			if !exists {
				log.Printf("跳过 %s: 无数据", name)
				continue
			}

			// 获取对应的解析器
			p := parser.GetParser(source.Parser)
			if p == nil {
				log.Printf("跳过 %s: 未知的解析器类型 %s", name, source.Parser)
				continue
			}

			entries, err = p.Parse(data)
			if err != nil {
				log.Printf("解析 %s 失败: %v", name, err)
				failed++
				continue
			}
		}

		parsedData[name] = entries
		log.Printf("解析 %s 完成: %d 条规则", name, len(entries))
	}

	// 上游失败过多时中止构建，避免残缺规则被发布
	if len(cfg.Upstream) > 0 && float64(failed)/float64(len(cfg.Upstream)) > maxFailRatio {
		log.Fatalf("数据源失败过多: %d/%d（阈值 %.0f%%），中止构建", failed, len(cfg.Upstream), maxFailRatio*100)
	}

	// 创建 writer
	w := writer.New("rules")
	lw := writer.New(filepath.Join("rules", "loon"))

	// 处理每个输出规则
	log.Println("正在生成规则文件...")
	for ruleName, rule := range cfg.Output {
		// 收集该规则的所有条目
		var allEntries, legacyEntries []types.Entry
		for _, sourceName := range rule.Sources {
			if entries, exists := parsedData[sourceName]; exists {
				allEntries = append(allEntries, entries...)
				legacyEntries = append(legacyEntries, clashCompatibleEntries(cfg.Upstream[sourceName].Parser, entries)...)
			}
		}

		// 合并去重排序，再剔除上游误分类条目
		merged := merger.ApplyExclude(merger.Merge(legacyEntries, rule.Behavior), rule.Exclude)

		// 写入文件
		if err := w.Write(rule.Filename, rule.Description, rule.Behavior, merged); err != nil {
			log.Fatalf("写入 %s 失败: %v", ruleName, err)
		}

		// Loon 与 classical 文本规则集共用同一份转换结果：
		// Loon 供 .lcf 订阅引用，.list 供 MiSub/SubConverter 等按 classical 消费。
		classicalEntries := merger.ApplyExclude(merger.MergeLoon(allEntries, rule.Behavior), rule.Exclude)
		baseFilename := strings.TrimSuffix(rule.Filename, filepath.Ext(rule.Filename))
		loonFilename := baseFilename + ".lsr"
		if err := lw.WriteLoon(loonFilename, classicalEntries); err != nil {
			log.Fatalf("写入 %s 失败: %v", loonFilename, err)
		}
		listFilename := baseFilename + ".list"
		if err := w.WriteClashList(listFilename, classicalEntries); err != nil {
			log.Fatalf("写入 %s 失败: %v", listFilename, err)
		}

		log.Printf("生成 %s / %s / %s 完成: %d 条规则", rule.Filename, loonFilename, listFilename, len(merged))
	}

	for name, rule := range cfg.LoonOutput {
		var entries []types.Entry
		for _, source := range rule.Sources {
			data, ok := parsedData[source]
			if !ok || len(data) == 0 {
				log.Fatalf("Loon 规则 %s 缺少上游 %s", name, source)
			}
			entries = append(entries, data...)
		}
		if err := lw.WriteLoon(rule.Filename, merger.ApplyExclude(merger.MergeLoon(entries, rule.Behavior), rule.Exclude)); err != nil {
			log.Fatalf("写入 %s 失败: %v", rule.Filename, err)
		}
	}
	configText, err := loontemplate.Generate()
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("rules", "loon", loontemplate.ConfigFilename), []byte(configText), 0644); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("rules", "loon", "LICENSE"), loontemplate.License, 0644); err != nil {
		log.Fatal(err)
	}
	attribution, err := os.ReadFile("templates/loon/README.md")
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("rules", "loon", "README.md"), attribution, 0644); err != nil {
		log.Fatal(err)
	}

	// 下载 GeoIP 文件
	log.Println("正在下载 GeoIP 文件...")
	if err := downloadGeoIP(cfg.GeoIP); err != nil {
		log.Fatalf("下载 GeoIP 文件失败: %v", err)
	}

	if err := artifacts.Validate(cfg, "rules", "geoip"); err != nil {
		log.Fatalf("产物验证失败: %v", err)
	}
	log.Println("构建完成!")
}

// downloadGeoIP 下载 GeoIP 文件
func downloadGeoIP(geoipConfig config.GeoIPConfig) error {
	// 确保 geoip 目录存在
	if err := os.MkdirAll("geoip", 0755); err != nil {
		return fmt.Errorf("创建 geoip 目录失败: %w", err)
	}

	client := &http.Client{
		Timeout: 60 * time.Second,
	}

	for _, file := range geoipConfig.Files {
		filePath := filepath.Join("geoip", file.Filename)

		// 检查文件是否已存在
		if _, err := os.Stat(filePath); err == nil {
			log.Printf("GeoIP 文件 %s 已存在，跳过下载", file.Filename)
			continue
		}

		log.Printf("正在下载 %s...", file.Filename)

		// 下载文件
		resp, err := client.Get(file.URL)
		if err != nil {
			return fmt.Errorf("下载 %s 失败: %w", file.Filename, err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("下载 %s 失败: HTTP 状态码 %d", file.Filename, resp.StatusCode)
		}

		// 写入文件
		outFile, err := os.Create(filePath + ".tmp")
		if err != nil {
			return fmt.Errorf("创建文件 %s 失败: %w", file.Filename, err)
		}

		if _, err := io.Copy(outFile, resp.Body); err != nil {
			outFile.Close()
			return fmt.Errorf("写入文件 %s 失败: %w", file.Filename, err)
		}

		if err := outFile.Close(); err != nil {
			return fmt.Errorf("关闭 %s 失败: %w", file.Filename, err)
		}
		if err := os.Rename(filePath+".tmp", filePath); err != nil {
			return err
		}
		log.Printf("下载 %s 完成", file.Filename)
	}

	return nil
}

// clashCompatibleEntries 保留旧解析器的 IPv6 类型排序和去重行为，避免改变现有 YAML 字节。
// Loon 始终使用修正后的原始条目；修复旧 Clash 数据语义需另行迁移。
func clashCompatibleEntries(parserType string, entries []types.Entry) []types.Entry {
	if parserType != "static" && parserType != "loyalsoldier" {
		return entries
	}
	result := append([]types.Entry(nil), entries...)
	for i := range result {
		if result[i].Type == "IP-CIDR6" {
			result[i].Type = "IP-CIDR"
		}
	}
	return result
}
