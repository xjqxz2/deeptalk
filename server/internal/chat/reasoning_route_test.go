package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"deeptalk/internal/provider"
)

func TestNormalizeReasoningEffort(t *testing.T) {
	cases := []struct {
		raw      string
		fallback string
		want     string
	}{
		{raw: "none", fallback: "high", want: "none"},
		{raw: "LOW", fallback: "high", want: "low"},
		{raw: "high", fallback: "high", want: "high"},
		{raw: " max ", fallback: "high", want: "max"},
		{raw: "medium", fallback: "high", want: "high"},
		{raw: "minimal", fallback: "high", want: "low"},
		{raw: "xhigh", fallback: "high", want: "high"},
		{raw: "ultra", fallback: "high", want: "max"},
		{raw: "我觉得是 high，因为需要多步推理", fallback: "high", want: "high"},
		{raw: "可选 none/low/high/max，答案是 high", fallback: "low", want: "high"},
		{raw: "{\"effort\":\"max\"}", fallback: "high", want: "max"},
		{raw: "不知道", fallback: "low", want: "low"},
		{raw: "", fallback: "high", want: "high"},
	}
	for _, tt := range cases {
		if got := normalizeReasoningEffort(tt.raw, tt.fallback); got != tt.want {
			t.Errorf("normalizeReasoningEffort(%q, %q) = %q, want %q", tt.raw, tt.fallback, got, tt.want)
		}
	}
}

func TestRouterHistoryOnlyKeepsRecentText(t *testing.T) {
	long := strings.Repeat("长", routerHistoryRunes+20)
	history := []provider.ChatMessage{
		{Role: "system", Content: systemPrompt},
		{Role: "system", Content: "摘要"},
		{Role: "user", Content: "第一轮"},
		{Role: "assistant", Content: "回答一"},
		{Role: "user", Content: "第二轮"},
		{Role: "assistant", Content: "回答二"},
		{Role: "user", Content: long},
	}
	recent := routerHistory(history)
	if len(recent) != routerHistoryMessages {
		t.Fatalf("len(recent) = %d, want %d", len(recent), routerHistoryMessages)
	}
	for _, message := range recent {
		if message.Role == "system" {
			t.Fatalf("system message leaked into router history")
		}
	}
	if recent[0].Content != "回答一" || recent[1].Content != "第二轮" {
		t.Fatalf("unexpected history: %+v", recent)
	}
	if count := utf8.RuneCountInString(recent[len(recent)-1].Content); count > routerHistoryRunes+1 {
		t.Fatalf("long message not truncated: %d runes", utf8.RuneCountInString(recent[len(recent)-1].Content))
	}
}

// routeTestService 创建带假上游的 Service；handler 接收一次 /chat/completions 请求。
func routeTestService(t *testing.T, handler func(body map[string]any) string) (*Service, *provider.Provider, *provider.Model) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		reply := handler(body)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", reply)
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	enc, err := provider.EncryptAPIKey("test-secret", "k-test")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	prov := &provider.Provider{Name: "test", BaseURL: srv.URL, APIStyle: provider.APIStyleChat, APIKeyEnc: enc}
	model := &provider.Model{ModelID: "test-model", DisplayName: "test"}
	svc := &Service{
		providers: provider.NewService(nil, "test-secret", true, nil, nil),
		cfg:       Config{ReasoningEffort: provider.ReasoningEffortHigh},
	}
	return svc, prov, model
}

func TestRouteReasoningUsesThinkingOffAndRecentHistory(t *testing.T) {
	var captured map[string]any
	svc, prov, model := routeTestService(t, func(body map[string]any) string {
		captured = body
		return "max"
	})
	history := []provider.ChatMessage{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: "旧问题"},
		{Role: "assistant", Content: "旧回答"},
		{Role: "user", Content: "当前问题"},
	}
	got := svc.routeReasoning(context.Background(), model, prov, history)
	if got != provider.ReasoningEffortMax {
		t.Fatalf("routeReasoning = %q, want max", got)
	}
	if captured["reasoning_effort"] != provider.ReasoningEffortNone {
		t.Fatalf("router reasoning_effort = %v, want none", captured["reasoning_effort"])
	}
	messages, _ := captured["messages"].([]any)
	if len(messages) != 2 {
		t.Fatalf("router messages = %d, want system + one folded user message", len(messages))
	}
	first, _ := messages[0].(map[string]any)
	if first["role"] != "system" || first["content"] != reasoningRouterPrompt {
		t.Fatalf("unexpected router system prompt: %v", first)
	}
	last, _ := messages[1].(map[string]any)
	input, _ := last["content"].(string)
	if last["role"] != "user" || !strings.Contains(input, "最近对话") ||
		!strings.Contains(input, "旧问题") || !strings.Contains(input, "旧回答") ||
		!strings.Contains(input, "当前问题") || !strings.Contains(input, "不要回答问题") {
		t.Fatalf("unexpected router input: %v", last)
	}
}

func TestRouteReasoningFallsBack(t *testing.T) {
	svc, prov, model := routeTestService(t, func(map[string]any) string { return "无法判断" })
	svc.cfg.ReasoningEffort = provider.ReasoningEffortLow
	if got := svc.routeReasoning(context.Background(), model, prov, []provider.ChatMessage{{Role: "user", Content: "hi"}}); got != provider.ReasoningEffortLow {
		t.Fatalf("fallback = %q, want low", got)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusInternalServerError)
	}))
	defer srv.Close()
	prov.BaseURL = srv.URL
	if got := svc.routeReasoning(context.Background(), model, prov, []provider.ChatMessage{{Role: "user", Content: "hi"}}); got != provider.ReasoningEffortLow {
		t.Fatalf("error fallback = %q, want low", got)
	}
}

func TestRouterTimeoutIsBounded(t *testing.T) {
	// 上游卡住时路由必须在 routerTimeout 内返回兜底，而不是把首字拖到 6 秒。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	enc, err := provider.EncryptAPIKey("test-secret", "k-test")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	prov := &provider.Provider{Name: "slow", BaseURL: srv.URL, APIStyle: provider.APIStyleChat, APIKeyEnc: enc}
	model := &provider.Model{ModelID: "test-model"}
	svc := &Service{
		providers: provider.NewService(nil, "test-secret", true, nil, nil),
		cfg:       Config{ReasoningEffort: provider.ReasoningEffortHigh},
	}
	start := time.Now()
	got := svc.routeReasoning(context.Background(), model, prov, []provider.ChatMessage{{Role: "user", Content: "hi"}})
	elapsed := time.Since(start)
	if got != provider.ReasoningEffortHigh {
		t.Fatalf("fallback = %q, want high", got)
	}
	if elapsed > routerTimeout+500*time.Millisecond {
		t.Fatalf("router took %s, want <= %s", elapsed, routerTimeout)
	}
}
