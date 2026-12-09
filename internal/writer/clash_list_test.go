package writer

import (
	"os"
	"path/filepath"
	"testing"

	"clash-rules-cn/internal/types"
)

func TestClashListSyntax(t *testing.T) {
	valid := []string{"DOMAIN,api.example.com", "DOMAIN-SUFFIX,example.com", "DOMAIN-KEYWORD,openai", "IP-CIDR,10.0.0.0/8", "IP-CIDR6,2001:db8::/32", "IP-CIDR,10.0.0.0/8,no-resolve"}
	for _, line := range valid {
		if err := ValidateClashListLine(line); err != nil {
			t.Errorf("%s: %v", line, err)
		}
	}
	invalid := []string{
		"payload:",
		"  - example.com",
		".example.com",
		"DOMAIN,",
		"DOMAIN-SUFFIX,http:",
		"DOMAIN,example.com,DIRECT",
		"UNKNOWN,example.com",
		// 进程/UA 规则依赖客户端运行时信息，不能进入远程规则集。
		"PROCESS-NAME,aria2",
		"USER-AGENT,TikTok*",
		"IP-ASN,62041,no-resolve",
		"GEOIP,CN",
		"IP-CIDR,2001:db8::/32",
		"IP-CIDR6,10.0.0.0/8",
		"IP-CIDR,not-an-ip",
	}
	for _, line := range invalid {
		if err := ValidateClashListLine(line); err == nil {
			t.Errorf("意外接受: %s", line)
		}
	}
}

func TestWriteClashListDropsProcessEntries(t *testing.T) {
	dir := t.TempDir()
	w := New(dir)
	entries := []types.Entry{
		{Type: "DOMAIN-SUFFIX", Payload: "openai.com"},
		{Type: "PROCESS-NAME", Payload: "aria2"},
		{Type: "USER-AGENT", Payload: "TikTok*"},
		{Type: "IP-CIDR", Payload: "10.0.0.0/8"},
	}
	if err := w.WriteClashList("test.list", entries); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "test.list"))
	if err != nil {
		t.Fatal(err)
	}
	want := "DOMAIN-SUFFIX,openai.com\nIP-CIDR,10.0.0.0/8\n"
	if string(got) != want {
		t.Fatalf("格式错误: %q", got)
	}
	if err := w.WriteClashList("empty.list", nil); err == nil {
		t.Fatal("空文件必须失败")
	}
	if err := w.WriteClashList("bad.list", []types.Entry{{Type: "DOMAIN-SUFFIX", Payload: "bad domain"}}); err == nil {
		t.Fatal("非法域名必须失败")
	}
}
