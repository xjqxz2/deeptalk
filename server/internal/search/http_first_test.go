package search

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 360 桌面结果页的最小真实结构：结果块是 li.res-list，标题在 h3.res-title a，
// 真实地址在 data-mdurl（href 是 so.com 的跳转链），摘要在 .res-desc。
const fixture360 = `<html><body><ul class="result">
<li class="res-list " data-res='{"tp":12}'>
  <h3 class="res-title "><a href="https://www.so.com/link?m=abc" data-mdurl="https://www.example.com/ai-news" target="_blank">AI News - 最新人工智能资讯</a></h3>
  <p class="res-desc">前 Anthropic 研究员创立的公司完成新一轮融资。</p>
</li>
<li class="res-list " data-res='{"tp":12}'>
  <h3 class="res-title "><a href="https://www.so.com/link?m=def" data-mdurl="https://www.example.com/ai-news" target="_blank">重复结果</a></h3>
  <p class="res-desc">同一地址出现两次，应当只保留一条。</p>
</li>
<li class="res-list " data-res='{"tp":12}'>
  <h3 class="res-title "><a href="https://www.so.com/link?m=ghi" target="_blank">没有 data-mdurl 的结果</a></h3>
  <p class="res-desc">退回到 href，让后续抓取跟着跳转。</p>
</li>
</ul></body></html>`

// 360 高频请求后返回的「访问异常页面」：没有 res-list 块，解析必须为空。
const fixture360Blocked = `<html><head><title>访问异常页面</title></head><body><p>请稍后再试</p></body></html>`

// TestParse360 校验 360 结果解析：data-mdurl 优先、href 兜底、去重、摘要。
func TestParse360(t *testing.T) {
	items := parseEngine("360", []byte(fixture360), 5, "https://www.so.com/s?q=test")
	if len(items) != 2 {
		t.Fatalf("got %d results, want 2: %+v", len(items), items)
	}
	if items[0].URL != "https://www.example.com/ai-news" {
		t.Errorf("应优先取 data-mdurl，得到 %q", items[0].URL)
	}
	if !strings.Contains(items[0].Title, "AI News") {
		t.Errorf("标题解析异常: %q", items[0].Title)
	}
	if !strings.Contains(items[0].Snippet, "Anthropic") {
		t.Errorf("摘要解析异常: %q", items[0].Snippet)
	}
	if items[1].URL != "https://www.so.com/link?m=ghi" {
		t.Errorf("没有 data-mdurl 时应退回 href，得到 %q", items[1].URL)
	}
}

// TestParse360BlockedPageIsEmpty 校验限流验证页解析为空（交给上层回退或其它引擎兜底）。
func TestParse360BlockedPageIsEmpty(t *testing.T) {
	if items := parseEngine("360", []byte(fixture360Blocked), 5, "https://www.so.com/s?q=test"); len(items) != 0 {
		t.Fatalf("验证页不应解析出结果: %+v", items)
	}
}

// TestSearchEngineHTTPFirst 校验搜索引擎结果页优先走普通 HTTP：
// HTTP 已经返回可解析结果时，不再启动浏览器（MCP 的 navigate 不应被调用）。
func TestSearchEngineHTTPFirst(t *testing.T) {
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, bingFixture)
	}))
	defer page.Close()

	mcp := &fakeMCP{html: bingFixture}
	svc := New(Config{
		Enabled:      true,
		ObscuraBin:   "obscura-not-installed-test",
		Engines:      []Engine{{Name: "bing", URL: page.URL + "?q={query}", Weight: 1}},
		MaxResults:   5,
		Timeout:      2 * time.Second,
		HTTPFallback: true,
		MCP:          mcp,
	})
	items, err := svc.Search(context.Background(), "DeepSeek V4 价格")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(items) != 1 || items[0].URL != "https://example.com/deepseek-v4" {
		t.Fatalf("HTTP 结果解析异常: %+v", items)
	}
	if mcp.navigate != 0 || mcp.evaluate != 0 {
		t.Errorf("HTTP 已拿到结果，不应再启动浏览器：navigate=%d evaluate=%d", mcp.navigate, mcp.evaluate)
	}
}

// TestSearchEngineFallsBackToBrowser 校验 HTTP 被反爬拦截（360 验证页）时回退浏览器渲染。
func TestSearchEngineFallsBackToBrowser(t *testing.T) {
	blocked := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, fixture360Blocked)
	}))
	defer blocked.Close()

	mcp := &fakeMCP{html: fixture360}
	svc := New(Config{
		Enabled:      true,
		ObscuraBin:   "obscura-not-installed-test",
		Engines:      []Engine{{Name: "360", URL: blocked.URL + "?q={query}", Weight: 1}},
		MaxResults:   5,
		Timeout:      2 * time.Second,
		HTTPFallback: true,
		MCP:          mcp,
	})
	items, err := svc.Search(context.Background(), "AI news")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(items) == 0 {
		t.Fatal("HTTP 被拦截后应当回退浏览器拿到结果")
	}
	if mcp.navigate == 0 {
		t.Error("HTTP 拿不到可解析结果时应当回退浏览器渲染")
	}
}
