package mcp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestHTTPTransportHeadersAndCall 验证 HTTP 传输能完成握手、抓到工具、带着
// 自定义请求头调用工具。这里用官方 SDK 的 server 端起一个真实服务，
// 不做任何 mock：握手、分帧、CallTool 全走真实协议。
func TestHTTPTransportHeadersAndCall(t *testing.T) {
	const (
		wantKey   = "test-key-36644131"
		wantOwner = "42"
	)

	handler := mcpsdk.NewStreamableHTTPHandler(func(*http.Request) *mcpsdk.Server {
		server := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "deepapps-test", Version: "0.1"}, nil)
		server.AddTool(
			&mcpsdk.Tool{
				Name:        "app_list",
				Description: "列出当前用户的应用",
				InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
			},
			func(_ context.Context, _ *mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
				return &mcpsdk.CallToolResult{
					Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: `{"apps":[],"ok":true}`}},
				}, nil
			},
		)
		return server
	}, &mcpsdk.StreamableHTTPOptions{Stateless: true})

	var gotKey, gotOwner string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("X-Deepapps-Key")
		gotOwner = r.Header.Get("X-Deepapps-Owner")
		handler.ServeHTTP(w, r)
	}))
	defer srv.Close()

	client, err := Start(context.Background(), Config{
		Endpoint: srv.URL,
		Headers: map[string]string{
			"X-Deepapps-Key":   wantKey,
			"X-Deepapps-Owner": wantOwner,
		},
		Timeout: 10 * time.Second,
	}, nil)
	if err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	defer func() { _ = client.Close() }()

	if !client.HasTool("app_list") {
		t.Fatalf("没有发现 app_list，实际工具: %v", client.ToolNames())
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := client.CallTool(ctx, "app_list", map[string]any{})
	if err != nil {
		t.Fatalf("CallTool 失败: %v", err)
	}
	if out != `{"apps":[],"ok":true}` {
		t.Fatalf("返回值不对: %q", out)
	}

	// 请求头必须真的到了服务端，否则归属用户隔离就是空的
	if gotKey != wantKey {
		t.Fatalf("X-Deepapps-Key 没有透传: %q", gotKey)
	}
	if gotOwner != wantOwner {
		t.Fatalf("X-Deepapps-Owner 没有透传: %q", gotOwner)
	}
}

// TestHTTPTransportToolError 验证工具返回 IsError 时客户端拿到错误而不是空串。
func TestHTTPTransportToolError(t *testing.T) {
	handler := mcpsdk.NewStreamableHTTPHandler(func(*http.Request) *mcpsdk.Server {
		server := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "deepapps-test", Version: "0.1"}, nil)
		server.AddTool(
			&mcpsdk.Tool{
				Name:        "app_deploy",
				Description: "部署",
				InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
			},
			func(_ context.Context, _ *mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
				return &mcpsdk.CallToolResult{
					IsError: true,
					Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: `{"code":"quota_exceeded"}`}},
				}, nil
			},
		)
		return server
	}, &mcpsdk.StreamableHTTPOptions{Stateless: true})

	srv := httptest.NewServer(handler)
	defer srv.Close()

	client, err := Start(context.Background(), Config{Endpoint: srv.URL, Timeout: 10 * time.Second}, nil)
	if err != nil {
		t.Fatalf("Start 失败: %v", err)
	}
	defer func() { _ = client.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := client.CallTool(ctx, "app_deploy", map[string]any{}); err == nil {
		t.Fatal("IsError 的结果应该返回错误")
	}
}
