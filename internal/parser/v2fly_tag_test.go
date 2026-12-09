package parser

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"clash-rules-cn/internal/types"
)

func TestV2flyDLCParserRespectsIncludeTagFilter(t *testing.T) {
	files := map[string]string{
		"/google": `
google.com
full:play.google.com
services.googleapis.cn @cn
domain:dl.google.com @cn # trailing comment
ads.google.com @cn @ads
blocked.google.com @!cn
include:google-sub
`,
		"/google-sub": `
sub-all.example.com
sub-cn.example.com @cn
`,
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	// 清空本测试用到的缓存键，避免受全局缓存影响
	globalV2flyCache.mu.Lock()
	delete(globalV2flyCache.data, "google")
	delete(globalV2flyCache.data, "google-sub")
	globalV2flyCache.mu.Unlock()

	p := NewV2flyDLCParser()
	p.baseURL = srv.URL + "/"

	// 场景 1：cn 通过 include:google@cn 只应引入带 @cn 的条目，且继承到无标签子 include
	cnRoot := []byte("cn\ninclude:google@cn\ninclude:google-sub\n")
	gotCN, err := p.Parse(cnRoot)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	wantCN := []types.Entry{
		{Type: "DOMAIN-SUFFIX", Payload: "cn"},
		{Type: "DOMAIN-SUFFIX", Payload: "services.googleapis.cn"},
		{Type: "DOMAIN-SUFFIX", Payload: "dl.google.com"},
		{Type: "DOMAIN-SUFFIX", Payload: "ads.google.com"},
		{Type: "DOMAIN-SUFFIX", Payload: "sub-cn.example.com"},
		{Type: "DOMAIN-SUFFIX", Payload: "sub-all.example.com"},
		{Type: "DOMAIN-SUFFIX", Payload: "sub-cn.example.com"},
	}
	if !reflect.DeepEqual(gotCN, wantCN) {
		t.Fatalf("include@cn 解析结果不符:\n got: %+v\nwant: %+v", gotCN, wantCN)
	}

	// 场景 2：无 tag 过滤时应完整返回所有条目
	pAll := NewV2flyDLCParser()
	pAll.baseURL = srv.URL + "/"
	gotAll, err := pAll.Parse([]byte("include:google\n"))
	if err != nil {
		t.Fatalf("无过滤解析失败: %v", err)
	}
	if len(gotAll) != 8 {
		t.Fatalf("无过滤模式预期 8 条，实际 %d 条: %+v", len(gotAll), gotAll)
	}
}
