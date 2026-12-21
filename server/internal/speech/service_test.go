package speech

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// buildWAV 按指定参数拼一个合法的 16 位 PCM WAV，用于构造测试音频。
// frames 是每声道采样帧数；data 为全零静音。
func buildWAV(sampleRate uint32, channels uint16, frames int, bits uint16) []byte {
	bytesPerFrame := int(channels) * int(bits/8)
	data := make([]byte, frames*bytesPerFrame)
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(36+len(data)))
	buf.WriteString("WAVE")
	buf.WriteString("fmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // PCM
	_ = binary.Write(&buf, binary.LittleEndian, channels)
	_ = binary.Write(&buf, binary.LittleEndian, sampleRate)
	_ = binary.Write(&buf, binary.LittleEndian, sampleRate*uint32(channels)*uint32(bits/8))
	_ = binary.Write(&buf, binary.LittleEndian, channels*uint16(bits/8))
	_ = binary.Write(&buf, binary.LittleEndian, bits)
	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(len(data)))
	buf.Write(data)
	return buf.Bytes()
}

// oggOpusStub 构造一个足够让 isOggOpus 识别的最小 Ogg Opus 头部（不做真实解码）。
func oggOpusStub() []byte {
	buf := make([]byte, 0, 64)
	buf = append(buf, []byte("OggS")...)
	buf = append(buf, 0x00, 0x02) // version, header type
	buf = append(buf, make([]byte, 22)...)
	buf = append(buf, []byte("OpusHead")...)
	buf = append(buf, make([]byte, 19)...)
	return buf
}

// newFakeASR 启动假上游，记录请求并返回预设响应；handler 可自定义响应。
func newFakeASR(t *testing.T, respond func(w http.ResponseWriter, r *http.Request)) (*httptest.Server, *[]byte, *map[string]string) {
	t.Helper()
	var gotAudio []byte
	meta := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		meta["method"] = r.Method
		meta["path"] = r.URL.Path
		meta["auth"] = r.Header.Get("Authorization")
		meta["content_type"] = r.Header.Get("Content-Type")
		mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != "multipart/form-data" {
			t.Errorf("content-type = %q, err = %v", r.Header.Get("Content-Type"), err)
		}
		reader := multipart.NewReader(r.Body, params["boundary"])
		part, err := reader.NextPart()
		if err == nil {
			meta["field"] = part.FormName()
			meta["filename"] = part.FileName()
			meta["part_content_type"] = part.Header.Get("Content-Type")
			gotAudio, _ = io.ReadAll(part)
		}
		respond(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, &gotAudio, &meta
}

// okResponse 是上游成功响应的 JSON。
func okResponse(text string, durationMS int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"request_id":  "req-test",
			"text":        text,
			"duration_ms": durationMS,
		})
	}
}

// TestTranscribeSuccess 校验请求构造（鉴权、multipart file 字段、音频字节）、响应解析与空白裁剪。
func TestTranscribeSuccess(t *testing.T) {
	audio := buildWAV(16000, 1, 32000, 16) // 2 秒
	srv, gotAudio, meta := newFakeASR(t, okResponse(" 上海今天天气怎么样？ ", 3200))
	svc := NewService(Config{
		APIKey:  func(context.Context) string { return " ds-key " },
		BaseURL: srv.URL,
		Timeout: 5 * time.Second,
	})
	if !svc.Enabled(context.Background()) {
		t.Fatal("configured service must report enabled")
	}
	out, err := svc.Transcribe(context.Background(), audio)
	if err != nil {
		t.Fatalf("transcribe: %v", err)
	}
	if out.Text != "上海今天天气怎么样？" || out.DurationMS != 3200 {
		t.Fatalf("result = %+v", out)
	}
	if (*meta)["method"] != http.MethodPost || (*meta)["path"] != "/v1/tools/asr" {
		t.Fatalf("request = %v", *meta)
	}
	if (*meta)["auth"] != "Bearer ds-key" {
		t.Fatalf("auth = %q", (*meta)["auth"])
	}
	if (*meta)["field"] != "file" || (*meta)["filename"] != "speech.wav" || (*meta)["part_content_type"] != "audio/wav" {
		t.Fatalf("multipart = %v", *meta)
	}
	if !bytes.Equal(*gotAudio, audio) {
		t.Fatalf("audio bytes mismatch: got %d want %d", len(*gotAudio), len(audio))
	}
}

// TestTranscribeWAV48kStereo 校验 48 kHz 双声道 WAV 可接受，且响应缺 duration_ms 时回退本地时长。
func TestTranscribeWAV48kStereo(t *testing.T) {
	audio := buildWAV(48000, 2, 48000, 16) // 1 秒
	srv, _, _ := newFakeASR(t, okResponse("你好", 0))
	svc := NewService(Config{
		APIKey:  func(context.Context) string { return "k" },
		BaseURL: srv.URL,
	})
	out, err := svc.Transcribe(context.Background(), audio)
	if err != nil {
		t.Fatalf("transcribe: %v", err)
	}
	if out.Text != "你好" {
		t.Fatalf("text = %q", out.Text)
	}
	// 1 秒 WAV：本地按 data 长度算出 1000ms，上游为 0 时回退它。
	if out.DurationMS < 990 || out.DurationMS > 1010 {
		t.Fatalf("duration = %d, want ~1000", out.DurationMS)
	}
}

// TestTranscribeOggOpus 校验 Ogg Opus 按原样透传给上游（filename / content-type 对应）。
func TestTranscribeOggOpus(t *testing.T) {
	audio := oggOpusStub()
	srv, gotAudio, meta := newFakeASR(t, okResponse("hello", 800))
	svc := NewService(Config{
		APIKey:  func(context.Context) string { return "k" },
		BaseURL: srv.URL,
	})
	out, err := svc.Transcribe(context.Background(), audio)
	if err != nil || out.Text != "hello" {
		t.Fatalf("out = %+v err = %v", out, err)
	}
	if (*meta)["filename"] != "speech.ogg" || (*meta)["part_content_type"] != "audio/ogg" {
		t.Fatalf("multipart = %v", *meta)
	}
	if !bytes.Equal(*gotAudio, audio) {
		t.Fatal("ogg bytes mismatch")
	}
}

// TestTranscribeRejectsInvalidAudio 校验所有非法音频都在本地被挡下，不会打到上游。
func TestTranscribeRejectsInvalidAudio(t *testing.T) {
	upstreamCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls++
		okResponse("不应到达", 1)(w, r)
	}))
	defer srv.Close()
	svc := NewService(Config{
		APIKey:  func(context.Context) string { return "k" },
		BaseURL: srv.URL,
	})

	// 采样率 11025 不在允许列表；声道 3 非法；8 位非法；浮点（format=3）非法。
	badRate := buildWAV(11025, 1, 1000, 16)
	badChannels := buildWAV(16000, 3, 1000, 16)
	badBits := buildWAV(16000, 1, 1000, 8)
	floatWAV := buildWAV(16000, 1, 1000, 16)
	// 把 fmt 里的 audioFormat 改成 3（IEEE float）。
	floatWAV[20] = 3
	truncated := buildWAV(16000, 1, 1000, 16)
	truncated = truncated[:len(truncated)-10] // data 块声明长度超过实际字节
	zeroData := buildWAV(16000, 1, 0, 16)
	// 121 秒 8k 单声道 16 位：约 1.94MB，超过 120 秒但未超 8MiB。
	tooLong := buildWAV(8000, 1, 8000*121, 16)
	// 8 MiB + 1 字节：直接超过大小上限（无需合法 WAV 头）。
	tooLarge := bytes.Repeat([]byte{0x41}, MaxAudioBytes+1)

	cases := []struct {
		name  string
		audio []byte
		want  error
	}{
		{name: "empty", audio: nil, want: ErrEmptyAudio},
		{name: "garbage", audio: []byte("not audio at all, definitely not wav"), want: ErrUnsupportedFormat},
		{name: "bad-rate", audio: badRate, want: ErrUnsupportedFormat},
		{name: "bad-channels", audio: badChannels, want: ErrUnsupportedFormat},
		{name: "bad-bits", audio: badBits, want: ErrUnsupportedFormat},
		{name: "float-format", audio: floatWAV, want: ErrUnsupportedFormat},
		{name: "truncated", audio: truncated, want: ErrUnsupportedFormat},
		{name: "zero-data", audio: zeroData, want: ErrEmptyAudio},
		{name: "too-long", audio: tooLong, want: ErrTooLong},
		{name: "too-large", audio: tooLarge, want: ErrTooLarge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.Transcribe(context.Background(), tc.audio)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
	if upstreamCalls != 0 {
		t.Fatalf("invalid audio must not hit upstream, calls = %d", upstreamCalls)
	}
}

// TestTranscribeExactly120Seconds 校验恰好 120 秒在允许范围内（边界不能误杀）。
func TestTranscribeExactly120Seconds(t *testing.T) {
	audio := buildWAV(8000, 1, 8000*120, 16)
	srv, _, _ := newFakeASR(t, okResponse("边界", 120000))
	svc := NewService(Config{
		APIKey:  func(context.Context) string { return "k" },
		BaseURL: srv.URL,
	})
	out, err := svc.Transcribe(context.Background(), audio)
	if err != nil {
		t.Fatalf("transcribe: %v", err)
	}
	if out.Text != "边界" {
		t.Fatalf("text = %q", out.Text)
	}
}

// TestParseWAVWithExtraChunk 校验 fmt 与 data 之间存在其它 RIFF 块（如 LIST）时仍能正确解析。
func TestParseWAVWithExtraChunk(t *testing.T) {
	base := buildWAV(16000, 1, 16000, 16) // 44 字节头 + 1 秒 data
	// 在 fmt 块之后、data 块之前插入一个 6 字节的 LIST 块（偶数长度）。
	extra := []byte("LIST\x06\x00\x00\x00INFOab")
	// 找到 "data" 块起点：buildWAV 的头是 12 + 8 + 16 = 36 字节，data 块从 36 开始。
	withExtra := make([]byte, 0, len(base)+len(extra))
	withExtra = append(withExtra, base[:36]...)
	withExtra = append(withExtra, extra...)
	withExtra = append(withExtra, base[36:]...)
	// 重新计算 RIFF 总长度。
	binary.LittleEndian.PutUint32(withExtra[4:8], uint32(len(withExtra)-8))

	info, err := parseWAV(withExtra)
	if err != nil {
		t.Fatalf("parseWAV: %v", err)
	}
	if info.format != "wav" || info.durationMS < 990 || info.durationMS > 1010 {
		t.Fatalf("info = %+v", info)
	}
}

// TestTranscribeNotConfigured 校验未配置 Key 时直接返回 ErrNotConfigured，不发请求。
func TestTranscribeNotConfigured(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	defer srv.Close()
	audio := buildWAV(16000, 1, 1600, 16)

	svc := NewService(Config{
		APIKey:  func(context.Context) string { return "   " },
		BaseURL: srv.URL,
	})
	if svc.Enabled(context.Background()) {
		t.Fatal("blank key must be disabled")
	}
	if _, err := svc.Transcribe(context.Background(), audio); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("err = %v, want ErrNotConfigured", err)
	}
	var nilSvc *Service
	if nilSvc.Enabled(context.Background()) {
		t.Fatal("nil service must be disabled")
	}
	if _, err := nilSvc.Transcribe(context.Background(), audio); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("nil service err = %v, want ErrNotConfigured", err)
	}
	if called {
		t.Fatal("unconfigured service must not call upstream")
	}
}

// TestTranscribeUpstreamErrors 校验上游各类状态码与坏响应的错误归类。
func TestTranscribeUpstreamErrors(t *testing.T) {
	audio := buildWAV(16000, 1, 1600, 16)
	cases := []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{name: "400", status: http.StatusBadRequest, body: `{"error":{"message":"bad audio"}}`, want: ErrRejected},
		{name: "408", status: http.StatusRequestTimeout, body: `{}`, want: ErrTimeout},
		{name: "413", status: http.StatusRequestEntityTooLarge, body: `{}`, want: ErrTooLarge},
		{name: "429", status: http.StatusTooManyRequests, body: `{}`, want: ErrBusy},
		{name: "503", status: http.StatusServiceUnavailable, body: `{}`, want: ErrBusy},
		{name: "504", status: http.StatusGatewayTimeout, body: `{}`, want: ErrTimeout},
		{name: "500", status: http.StatusInternalServerError, body: `oops`, want: ErrUpstream},
		{name: "bad-json", status: http.StatusOK, body: `not json`, want: ErrUpstream},
		{name: "blank-text", status: http.StatusOK, body: `{"text":"  ","duration_ms":10}`, want: ErrEmptyTranscript},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			svc := NewService(Config{
				APIKey:  func(context.Context) string { return "k" },
				BaseURL: srv.URL,
			})
			_, err := svc.Transcribe(context.Background(), audio)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

// TestTranscribeTimeout 校验本地超时被归为 ErrTimeout。
func TestTranscribeTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
			okResponse("迟到", 1)(w, r)
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	svc := NewService(Config{
		APIKey:  func(context.Context) string { return "k" },
		BaseURL: srv.URL,
		Timeout: 30 * time.Millisecond,
	})
	_, err := svc.Transcribe(context.Background(), buildWAV(16000, 1, 1600, 16))
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("err = %v, want ErrTimeout", err)
	}
}

// TestTranscribeNetworkError 校验连不上上游时归为 ErrUpstream。
func TestTranscribeNetworkError(t *testing.T) {
	svc := NewService(Config{
		APIKey:  func(context.Context) string { return "k" },
		BaseURL: "http://127.0.0.1:1",
		Timeout: time.Second,
	})
	_, err := svc.Transcribe(context.Background(), buildWAV(16000, 1, 1600, 16))
	if !errors.Is(err, ErrUpstream) {
		t.Fatalf("err = %v, want ErrUpstream", err)
	}
}

// TestAPIKeyFunctionReadFresh 校验 APIKey 是每次调用现读（后台改完立即生效）。
func TestAPIKeyFunctionReadFresh(t *testing.T) {
	current := ""
	srv, _, _ := newFakeASR(t, okResponse("好", 100))
	svc := NewService(Config{
		APIKey:  func(context.Context) string { return current },
		BaseURL: srv.URL,
	})
	ctx := context.Background()
	if svc.Enabled(ctx) {
		t.Fatal("empty key should be disabled")
	}
	current = "fresh-key"
	if !svc.Enabled(ctx) {
		t.Fatal("key should be picked up on next call")
	}
	if _, err := svc.Transcribe(ctx, buildWAV(16000, 1, 1600, 16)); err != nil {
		t.Fatalf("transcribe: %v", err)
	}
}

// TestUpstreamMessageExtract 校验错误体提取不会把超长原文塞进错误链。
func TestUpstreamMessageExtract(t *testing.T) {
	if got := upstreamMessage([]byte(`{"error":{"message":"rate limited"}}`)); got != "rate limited" {
		t.Fatalf("got %q", got)
	}
	long := strings.Repeat("x", 500)
	if got := upstreamMessage([]byte(long)); len([]rune(got)) > 200 {
		t.Fatalf("message not truncated: len=%d", len([]rune(got)))
	}
}
