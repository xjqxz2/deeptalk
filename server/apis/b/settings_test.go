package b

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"deeptalk/internal/audit"
	"deeptalk/internal/provider"
	"deeptalk/internal/setting"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// newSettingsTestRouter 用临时 SQLite 装配设置控制器（不挂鉴权，便于专测设置读写）。
func newSettingsTestRouter(t *testing.T, secret string) (*gin.Engine, *setting.Service, *gorm.DB) {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "settings.db") + "?_pragma=busy_timeout(5000)"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	for name, migrate := range map[string]func(*gorm.DB) error{
		"setting": setting.Migrate, "provider": provider.Migrate, "audit": audit.Migrate,
	} {
		if err := migrate(db); err != nil {
			t.Fatalf("migrate %s: %v", name, err)
		}
	}
	settings := setting.NewService(db)
	audits := audit.NewService(db)
	providers := provider.NewService(db, secret, true, settings, audits)
	controller := NewSettingsController(settings, providers, audits, dsn, secret)
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/b/settings", controller.Get)
	router.PUT("/b/settings", controller.Update)
	return router, settings, db
}

// settingsEnvelope 是设置接口响应的测试投影。
type settingsEnvelope struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data struct {
		HasSpeechKey         bool   `json:"has_speech_key"`
		SpeechDeepSeekMasked string `json:"speech_deepseek_masked"`
		HasSearchKey         bool   `json:"has_search_key"`
		SearchDeepSeekMasked string `json:"search_deepseek_masked"`
	} `json:"data"`
}

// callSettings 发出一次设置请求并解析信封。
func callSettings(t *testing.T, router *gin.Engine, method, body string) settingsEnvelope {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = bytes.NewBufferString(body)
	}
	req := httptest.NewRequest(method, "/b/settings", reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("%s status = %d body=%s", method, rec.Code, rec.Body.String())
	}
	var env settingsEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if env.Code != 0 {
		t.Fatalf("%s code = %d msg=%q", method, env.Code, env.Msg)
	}
	return env
}

// TestSpeechKeySettings 校验语音 Key 的独立保存、加密落库、掩码回显与互不覆盖。
func TestSpeechKeySettings(t *testing.T) {
	const secret = "test-secret"
	router, settings, _ := newSettingsTestRouter(t, secret)
	ctx := context.Background()

	// 初始未配置：两项密钥都应为 false。
	initial := callSettings(t, router, http.MethodGet, "")
	if initial.Data.HasSpeechKey || initial.Data.SpeechDeepSeekMasked != "" {
		t.Fatalf("initial speech key state = %+v", initial.Data)
	}
	if initial.Data.HasSearchKey {
		t.Fatalf("initial search key should be false: %+v", initial.Data)
	}

	// 保存语音 Key：响应只回掩码，不泄露明文；库里是加密串。
	const speechKey = "sk-voice-secret-123456"
	saved := callSettings(t, router, http.MethodPut, `{"speech_deepseek_key":"  `+speechKey+`  "}`)
	if !saved.Data.HasSpeechKey || saved.Data.SpeechDeepSeekMasked == "" {
		t.Fatalf("saved speech state = %+v", saved.Data)
	}
	if strings.Contains(saved.Data.SpeechDeepSeekMasked, speechKey) {
		t.Fatalf("masked value leaks plaintext: %q", saved.Data.SpeechDeepSeekMasked)
	}
	stored := settings.Get(ctx, setting.KeySpeechDeepSeekKey, "")
	if stored == "" || stored == speechKey || strings.Contains(stored, speechKey) {
		t.Fatalf("speech key must be encrypted at rest, got %q", stored)
	}
	plain, err := provider.DecryptAPIKey(secret, stored)
	if err != nil || plain != speechKey {
		t.Fatalf("decrypt = %q err = %v", plain, err)
	}

	// 留空/纯空白不修改已有 Key。
	_ = callSettings(t, router, http.MethodPut, `{"speech_deepseek_key":"   "}`)
	if got := settings.Get(ctx, setting.KeySpeechDeepSeekKey, ""); got != stored {
		t.Fatalf("blank update must not overwrite speech key")
	}

	// 更新检索 Key 不得影响语音 Key（两项独立）。
	_ = callSettings(t, router, http.MethodPut, `{"search_deepseek_key":"sk-search-only"}`)
	if got := settings.Get(ctx, setting.KeySpeechDeepSeekKey, ""); got != stored {
		t.Fatalf("saving search key must not touch speech key")
	}
	after := callSettings(t, router, http.MethodGet, "")
	if !after.Data.HasSpeechKey || !after.Data.HasSearchKey {
		t.Fatalf("both keys should be configured: %+v", after.Data)
	}
	searchEnc := settings.Get(ctx, setting.KeySearchDeepSeekKey, "")
	if searchPlain, err := provider.DecryptAPIKey(secret, searchEnc); err != nil || searchPlain != "sk-search-only" {
		t.Fatalf("search key decrypt = %q err = %v", searchPlain, err)
	}

	// 语音 Key 也可被新值覆盖，解密结果随之更新。
	const rotated = "sk-voice-rotated"
	_ = callSettings(t, router, http.MethodPut, `{"speech_deepseek_key":"`+rotated+`"}`)
	rotatedPlain, err := provider.DecryptAPIKey(secret, settings.Get(ctx, setting.KeySpeechDeepSeekKey, ""))
	if err != nil || rotatedPlain != rotated {
		t.Fatalf("rotated key decrypt = %q err = %v", rotatedPlain, err)
	}
}
