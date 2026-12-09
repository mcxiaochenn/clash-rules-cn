package writer

import (
	"bufio"
	"fmt"
	"net"
	"strings"

	"clash-rules-cn/internal/types"
)

// ValidateClashListLine 检查 mihomo classical 文本规则集中的一行。
// mihomo 的 classical rule-provider 只接受「类型,匹配值」形式的规则行；
// 进程、UA 这类依赖客户端运行时信息的规则不能放进远程规则集，必须显式拒绝。
func ValidateClashListLine(line string) error {
	fields := strings.Split(line, ",")
	if len(fields) < 2 || len(fields) > 3 {
		return fmt.Errorf("无效 Clash 文本规则: %q", line)
	}
	kind, payload := fields[0], fields[1]
	if strings.TrimSpace(payload) == "" {
		return fmt.Errorf("无效 Clash 文本规则: %q", line)
	}
	ipRule := kind == "IP-CIDR" || kind == "IP-CIDR6"
	if len(fields) == 3 && (!ipRule || fields[2] != "no-resolve") {
		return fmt.Errorf("无效规则参数: %q", line)
	}
	switch kind {
	case "DOMAIN", "DOMAIN-SUFFIX", "DOMAIN-KEYWORD":
		if strings.ContainsAny(payload, " \t\r\n:") {
			return fmt.Errorf("无效域名或匹配模式: %q", line)
		}
	case "IP-CIDR", "IP-CIDR6":
		ip, _, err := net.ParseCIDR(payload)
		if err != nil || (ip.To4() == nil) != (kind == "IP-CIDR6") {
			return fmt.Errorf("CIDR 协议族不匹配: %q", line)
		}
	default:
		return fmt.Errorf("不支持的 Clash 文本规则类型: %q", kind)
	}
	return nil
}

// IsClashListEntry 判断条目能否写入 classical 文本规则集。
// 域名与 CIDR 之外的条目（如 PROCESS-NAME）会被丢弃，避免产物无法被客户端解析。
func IsClashListEntry(entry types.Entry) bool {
	switch entry.Type {
	case "DOMAIN", "DOMAIN-SUFFIX", "DOMAIN-KEYWORD", "IP-CIDR", "IP-CIDR6":
		return true
	default:
		return false
	}
}

// WriteClashList 写出 mihomo/Clash classical behavior 的文本规则集。
// 相比 YAML 规则集，文本格式可被 MiSub、SubConverter 等按 classical 消费，
// 内容与 Loon 规则集保持一致（同一份 MergeLoon 结果）。
func (w *Writer) WriteClashList(filename string, entries []types.Entry) error {
	if len(entries) == 0 {
		return fmt.Errorf("Clash 文本规则 %s 为空", filename)
	}
	return w.writeFile(filename, func(out *bufio.Writer) error {
		for _, entry := range entries {
			if !IsClashListEntry(entry) {
				continue
			}
			line := entry.Type + "," + entry.Payload
			if err := ValidateClashListLine(line); err != nil {
				return err
			}
			if _, err := fmt.Fprintln(out, line); err != nil {
				return err
			}
		}
		return nil
	})
}
