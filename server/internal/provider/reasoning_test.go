package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestResolveReasoningEffort(t *testing.T) {
	cases := []struct {
		name     string
		thinking bool
		effort   string
		want     string
	}{
		{name: "off regardless of effort", thinking: false, effort: "max", want: ReasoningEffortNone},
		{name: "off when empty", thinking: false, effort: "", want: ReasoningEffortNone},
		{name: "keeps low", thinking: true, effort: "low", want: ReasoningEffortLow},
		{name: "keeps high", thinking: true, effort: "high", want: ReasoningEffortHigh},
		{name: "keeps max", thinking: true, effort: "max", want: ReasoningEffortMax},
		{name: "maps medium to high", thinking: true, effort: "medium", want: ReasoningEffortHigh},
		{name: "maps minimal to low", thinking: true, effort: "minimal", want: ReasoningEffortLow},
		{name: "maps xhigh to high", thinking: true, effort: "xhigh", want: ReasoningEffortHigh},
		{name: "maps ultra to max", thinking: true, effort: "ultra", want: ReasoningEffortMax},
		{name: "defaults to high", thinking: true, effort: "", want: ReasoningEffortHigh},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			if got := ResolveReasoningEffort(tt.thinking, tt.effort); got != tt.want {
				t.Fatalf("ResolveReasoningEffort(%v, %q) = %q, want %q", tt.thinking, tt.effort, got, tt.want)
			}
		})
	}
}

// chatPayload 向测试上游发一次 chat 流式请求并返回解析后的请求体。
func chatPayload(t *testing.T, deepThinking bool, effort string) map[string]any {
	t.Helper()
	var payload map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode payload: %v", err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	enc, err := EncryptAPIKey("test-secret", "k-test")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	prov := testProvider(srv.URL, APIStyleChat)
	prov.APIKeyEnc = enc
	s := &Service{secret: "test-secret"}
	if _, _, err := s.StreamCompletionWithTools(context.Background(), prov, "m",
		[]ChatMessage{{Role: "user", Content: "hi"}}, deepThinking, effort, 128, 5*time.Second, nil,
		func(StreamEvent) error { return nil }); err != nil {
		t.Fatalf("stream: %v", err)
	}
	return payload
}

func TestChatPayloadSendsExplicitReasoningEffort(t *testing.T) {
	if got := chatPayload(t, false, ""); got["reasoning_effort"] != ReasoningEffortNone {
		t.Fatalf("non-thinking reasoning_effort = %v, want none", got["reasoning_effort"])
	}
	// deepThinking=false 优先于传入的档位，避免辅助调用被误开思考。
	if got := chatPayload(t, false, "max"); got["reasoning_effort"] != ReasoningEffortNone {
		t.Fatalf("non-thinking reasoning_effort = %v, want none", got["reasoning_effort"])
	}
	if got := chatPayload(t, true, "max"); got["reasoning_effort"] != ReasoningEffortMax {
		t.Fatalf("thinking reasoning_effort = %v, want max", got["reasoning_effort"])
	}
	if got := chatPayload(t, true, "medium"); got["reasoning_effort"] != ReasoningEffortHigh {
		t.Fatalf("medium should map to high, got %v", got["reasoning_effort"])
	}
}

func TestResponsesPayloadSendsExplicitReasoningEffort(t *testing.T) {
	cases := []struct {
		name     string
		thinking bool
		effort   string
		want     string
	}{
		{name: "off", thinking: false, effort: "", want: ReasoningEffortNone},
		{name: "max", thinking: true, effort: "max", want: ReasoningEffortMax},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			var payload map[string]any
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Errorf("decode payload: %v", err)
				}
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"ok\"}\n\n")
				fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"usage\":{\"input_tokens\":1,\"output_tokens\":1}}}\n\n")
			}))
			defer srv.Close()
			s := &Service{}
			if _, _, err := s.streamResponses(context.Background(),
				testProvider(srv.URL, APIStyleResponses), "k-test", "m",
				[]ChatMessage{{Role: "user", Content: "hi"}}, tt.thinking, tt.effort, 128, 5*time.Second, nil,
				func(StreamEvent) error { return nil }); err != nil {
				t.Fatalf("stream: %v", err)
			}
			reasoning, ok := payload["reasoning"].(map[string]any)
			if !ok {
				t.Fatalf("reasoning payload missing: %v", payload["reasoning"])
			}
			if reasoning["effort"] != tt.want {
				t.Fatalf("reasoning.effort = %v, want %q", reasoning["effort"], tt.want)
			}
		})
	}
}
