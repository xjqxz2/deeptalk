package c

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"

	"deeptalk/apis/responses"
	"deeptalk/internal/speech"

	"github.com/gin-gonic/gin"
)

// testEnvelope 是控制器测试用的统一信封投影。
type testEnvelope struct {
	Code int             `json:"code"` // 业务码
	Msg  string          `json:"msg"`  // 提示消息
	Data json.RawMessage `json:"data"` // 业务数据
}

// newSpeechTestRouter 只挂语音控制器，绕开鉴权（鉴权在 router_test 中单独覆盖）。
func newSpeechTestRouter(svc *speech.Service) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	controller := NewSpeechController(svc)
	router.GET("/speech/config", controller.Config)
	router.POST("/speech/transcribe", controller.Transcribe)
	return router
}

// testWAV 拼一个 16 kHz 单声道 16 位 PCM WAV（全零静音）。
func testWAV(frames int) []byte {
	dataLen := frames * 2
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(36+dataLen))
	buf.WriteString("WAVEfmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16000))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(32000))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(16))
	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(dataLen))
	buf.Write(make([]byte, dataLen))
	return buf.Bytes()
}

// newMultipartSpeechRequest 构造上传 file 字段的 multipart 请求。
func newMultipartSpeechRequest(t *testing.T, filename string, content []byte, contentType string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if filename != "" || content != nil {
		header := make(textproto.MIMEHeader)
		header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s"`, filename))
		if contentType != "" {
			header.Set("Content-Type", contentType)
		}
		part, err := writer.CreatePart(header)
		if err != nil {
			t.Fatalf("create part: %v", err)
		}
		_, _ = part.Write(content)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/speech/transcribe", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req
}

// newFakeSpeechASR 启动假 DeepSeek ASR 上游，返回指定状态码与响应体。
func newFakeSpeechASR(t *testing.T, status int, text string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/tools/asr" || r.Method != http.MethodPost {
			t.Errorf("unexpected upstream request %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer voice-key" {
			t.Errorf("upstream auth = %q", r.Header.Get("Authorization"))
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":{"message":"upstream failure"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"request_id":  "req-1",
			"text":        text,
			"duration_ms": 1500,
		})
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestSpeechConfig 校验能力开关：nil / 未配置 Key 时 enabled=false，配置后 true。
func TestSpeechConfig(t *testing.T) {
	cases := []struct {
		name string
		svc  *speech.Service
		want bool
	}{
		{name: "nil-service", svc: nil, want: false},
		{name: "no-key", svc: speech.NewService(speech.Config{APIKey: func(context.Context) string { return "" }}), want: false},
		{name: "with-key", svc: speech.NewService(speech.Config{APIKey: func(context.Context) string { return "voice-key" }}), want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			router := newSpeechTestRouter(tc.svc)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/speech/config", nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			var env testEnvelope
			if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
				t.Fatalf("decode: %v", err)
			}
			var cfg struct {
				Enabled bool `json:"enabled"`
			}
			_ = json.Unmarshal(env.Data, &cfg)
			if env.Code != 0 || cfg.Enabled != tc.want {
				t.Fatalf("code=%d enabled=%v, want enabled=%v", env.Code, cfg.Enabled, tc.want)
			}
		})
	}
}

// TestSpeechTranscribeSuccess 校验上传录音 → 上游转写 → 返回文本与时长。
func TestSpeechTranscribeSuccess(t *testing.T) {
	srv := newFakeSpeechASR(t, http.StatusOK, "  今天天气怎么样？ ")
	svc := speech.NewService(speech.Config{
		APIKey:  func(context.Context) string { return "voice-key" },
		BaseURL: srv.URL,
	})
	router := newSpeechTestRouter(svc)
	req := newMultipartSpeechRequest(t, "speech.wav", testWAV(16000), "audio/wav")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var env testEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if env.Code != 0 {
		t.Fatalf("code = %d msg = %q", env.Code, env.Msg)
	}
	var data struct {
		Text       string `json:"text"`
		DurationMS int    `json:"duration_ms"`
	}
	_ = json.Unmarshal(env.Data, &data)
	if data.Text != "今天天气怎么样？" || data.DurationMS != 1500 {
		t.Fatalf("data = %+v", data)
	}
}

// TestSpeechTranscribeFailures 校验各类失败场景的错误码与用户可读文案。
func TestSpeechTranscribeFailures(t *testing.T) {
	okASR := newFakeSpeechASR(t, http.StatusOK, "你好")
	cases := []struct {
		name       string
		svc        *speech.Service
		req        func(t *testing.T) *http.Request
		wantHTTP   int
		wantCode   int
		wantMsgSub string
	}{
		{
			name: "nil-service",
			svc:  nil,
			req: func(t *testing.T) *http.Request {
				return newMultipartSpeechRequest(t, "speech.wav", testWAV(1600), "audio/wav")
			},
			wantHTTP:   http.StatusBadRequest,
			wantCode:   responses.CodeInvalidArgument,
			wantMsgSub: "语音输入尚未开启",
		},
		{
			name: "unconfigured-key",
			svc: speech.NewService(speech.Config{
				APIKey:  func(context.Context) string { return "" },
				BaseURL: okASR.URL,
			}),
			req: func(t *testing.T) *http.Request {
				return newMultipartSpeechRequest(t, "speech.wav", testWAV(1600), "audio/wav")
			},
			wantHTTP:   http.StatusBadRequest,
			wantCode:   responses.CodeInvalidArgument,
			wantMsgSub: "语音输入尚未开启",
		},
		{
			name: "missing-file",
			svc: speech.NewService(speech.Config{
				APIKey:  func(context.Context) string { return "voice-key" },
				BaseURL: okASR.URL,
			}),
			req:        func(t *testing.T) *http.Request { return newMultipartSpeechRequest(t, "", nil, "") },
			wantHTTP:   http.StatusBadRequest,
			wantCode:   responses.CodeInvalidArgument,
			wantMsgSub: "没有收到录音文件",
		},
		{
			name: "garbage-audio",
			svc: speech.NewService(speech.Config{
				APIKey:  func(context.Context) string { return "voice-key" },
				BaseURL: okASR.URL,
			}),
			req: func(t *testing.T) *http.Request {
				return newMultipartSpeechRequest(t, "speech.wav", []byte("not a wav"), "audio/wav")
			},
			wantHTTP:   http.StatusBadRequest,
			wantCode:   responses.CodeInvalidArgument,
			wantMsgSub: "录音格式无法识别",
		},
		{
			name: "empty-transcript",
			svc: speech.NewService(speech.Config{
				APIKey:  func(context.Context) string { return "voice-key" },
				BaseURL: newFakeSpeechASR(t, http.StatusOK, "   ").URL,
			}),
			req: func(t *testing.T) *http.Request {
				return newMultipartSpeechRequest(t, "speech.wav", testWAV(1600), "audio/wav")
			},
			wantHTTP:   http.StatusBadRequest,
			wantCode:   responses.CodeInvalidArgument,
			wantMsgSub: "没有识别到语音内容",
		},
		{
			name: "upstream-busy",
			svc: speech.NewService(speech.Config{
				APIKey:  func(context.Context) string { return "voice-key" },
				BaseURL: newFakeSpeechASR(t, http.StatusTooManyRequests, "").URL,
			}),
			req: func(t *testing.T) *http.Request {
				return newMultipartSpeechRequest(t, "speech.wav", testWAV(1600), "audio/wav")
			},
			wantHTTP:   http.StatusBadGateway,
			wantCode:   responses.CodeUpstream,
			wantMsgSub: "语音识别服务繁忙",
		},
		{
			name: "upstream-rejected",
			svc: speech.NewService(speech.Config{
				APIKey:  func(context.Context) string { return "voice-key" },
				BaseURL: newFakeSpeechASR(t, http.StatusBadRequest, "").URL,
			}),
			req: func(t *testing.T) *http.Request {
				return newMultipartSpeechRequest(t, "speech.wav", testWAV(1600), "audio/wav")
			},
			wantHTTP:   http.StatusBadRequest,
			wantCode:   responses.CodeInvalidArgument,
			wantMsgSub: "语音无法识别或未通过审核",
		},
		{
			name: "too-large-file",
			svc: speech.NewService(speech.Config{
				APIKey:  func(context.Context) string { return "voice-key" },
				BaseURL: okASR.URL,
			}),
			req: func(t *testing.T) *http.Request {
				return newMultipartSpeechRequest(t, "speech.wav", make([]byte, speech.MaxAudioBytes+1), "audio/wav")
			},
			wantHTTP:   http.StatusBadRequest,
			wantCode:   responses.CodeInvalidArgument,
			wantMsgSub: "录音文件过大",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			router := newSpeechTestRouter(tc.svc)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, tc.req(t))
			if rec.Code != tc.wantHTTP {
				t.Fatalf("status = %d, want %d body=%s", rec.Code, tc.wantHTTP, rec.Body.String())
			}
			var env testEnvelope
			if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if env.Code != tc.wantCode {
				t.Fatalf("code = %d, want %d msg=%q", env.Code, tc.wantCode, env.Msg)
			}
			if !strings.Contains(env.Msg, tc.wantMsgSub) {
				t.Fatalf("msg = %q, want contains %q", env.Msg, tc.wantMsgSub)
			}
		})
	}
}
