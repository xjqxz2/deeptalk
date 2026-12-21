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
	"path/filepath"
	"strings"
	"testing"

	"deeptalk/apis/responses"
	"deeptalk/internal/speech"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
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

// newSpeechUsageDB 创建带语音用量表的临时 SQLite，用于验证转写成功后记账。
func newSpeechUsageDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "speech-usage.db") + "?_pragma=busy_timeout(5000)"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := speech.Migrate(db); err != nil {
		t.Fatalf("migrate speech: %v", err)
	}
	return db
}

// TestSpeechTranscribeRecordsUsage 校验成功转写会记录语音时长，失败请求不记账。
func TestSpeechTranscribeRecordsUsage(t *testing.T) {
	db := newSpeechUsageDB(t)
	okSrv := newFakeSpeechASR(t, http.StatusOK, "记账测试")
	svc := speech.NewService(speech.Config{
		APIKey:  func(context.Context) string { return "voice-key" },
		BaseURL: okSrv.URL,
		DB:      db,
	})
	router := newSpeechTestRouter(svc)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, newMultipartSpeechRequest(t, "speech.wav", testWAV(1600), "audio/wav"))
	if rec.Code != http.StatusOK {
		t.Fatalf("success status = %d body=%s", rec.Code, rec.Body.String())
	}
	var rows []speech.Usage
	if err := db.Order("id ASC").Find(&rows).Error; err != nil {
		t.Fatalf("query usage: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("usage rows = %d, want 1", len(rows))
	}
	// fake 上游固定返回 duration_ms=1500 → 计费秒数向上取整 2 秒。
	if rows[0].DurationMS != 1500 || rows[0].BillableSeconds != 2 {
		t.Fatalf("usage row = %+v, want duration_ms=1500 billable=2", rows[0])
	}

	// 上游失败（429）：用户拿到错误提示，且不产生用量记录。
	busySrv := newFakeSpeechASR(t, http.StatusTooManyRequests, "")
	failSvc := speech.NewService(speech.Config{
		APIKey:  func(context.Context) string { return "voice-key" },
		BaseURL: busySrv.URL,
		DB:      db,
	})
	failRouter := newSpeechTestRouter(failSvc)
	failRec := httptest.NewRecorder()
	failRouter.ServeHTTP(failRec, newMultipartSpeechRequest(t, "speech.wav", testWAV(1600), "audio/wav"))
	if failRec.Code != http.StatusBadGateway {
		t.Fatalf("busy status = %d, want 502", failRec.Code)
	}
	var afterFail []speech.Usage
	if err := db.Find(&afterFail).Error; err != nil {
		t.Fatalf("query usage after failure: %v", err)
	}
	if len(afterFail) != 1 {
		t.Fatalf("usage rows after failure = %d, want 1 (failed call must not be recorded)", len(afterFail))
	}
}
