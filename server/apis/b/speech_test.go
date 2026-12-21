package b

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"deeptalk/apis/responses"
	"deeptalk/internal/speech"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// speechStatsEnvelope 是语音统计接口响应的测试投影。
type speechStatsEnvelope struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data struct {
		Granularity string `json:"granularity"`
		Buckets     []struct {
			Key             string `json:"key"`
			Label           string `json:"label"`
			Count           int64  `json:"count"`
			DurationMS      int64  `json:"duration_ms"`
			BillableSeconds int64  `json:"billable_seconds"`
		} `json:"buckets"`
		Totals struct {
			Count           int64 `json:"count"`
			DurationMS      int64 `json:"duration_ms"`
			BillableSeconds int64 `json:"billable_seconds"`
		} `json:"totals"`
	} `json:"data"`
}

// newSpeechStatsTestRouter 用临时 SQLite 装配语音统计控制器，并注入可调时钟。
func newSpeechStatsTestRouter(t *testing.T, now *time.Time) (*gin.Engine, *speech.Service) {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "speech-stats.db") + "?_pragma=busy_timeout(5000)"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := speech.Migrate(db); err != nil {
		t.Fatalf("migrate speech: %v", err)
	}
	svc := speech.NewService(speech.Config{
		APIKey:   func(context.Context) string { return "voice-key" },
		DB:       db,
		Location: time.FixedZone("CST", 8*3600),
		Now:      func() time.Time { return *now },
	})
	gin.SetMode(gin.TestMode)
	router := gin.New()
	controller := NewSpeechStatsController(svc)
	router.GET("/speech/stats", controller.Stats)
	return router, svc
}

// getSpeechStats 发出统计请求并解析信封。
func getSpeechStats(t *testing.T, router *gin.Engine, query string) (*httptest.ResponseRecorder, speechStatsEnvelope) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/speech/stats"+query, nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	var env speechStatsEnvelope
	_ = json.Unmarshal(rec.Body.Bytes(), &env)
	return rec, env
}

// TestSpeechStatsController 校验统计接口的粒度、补零桶、合计与默认参数。
func TestSpeechStatsController(t *testing.T) {
	cst := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 12, 21, 11, 30, 0, 0, cst)
	router, svc := newSpeechStatsTestRouter(t, &now)
	ctx := context.Background()

	// 记录三条：今天 2 条（1500ms→2s、500ms→1s），昨天 1 条（2000ms→2s）。
	now = time.Date(2026, 12, 20, 22, 0, 0, 0, cst)
	if err := svc.RecordUsage(ctx, 1, 2000); err != nil {
		t.Fatalf("record: %v", err)
	}
	now = time.Date(2026, 12, 21, 9, 0, 0, 0, cst)
	if err := svc.RecordUsage(ctx, 1, 1500); err != nil {
		t.Fatalf("record: %v", err)
	}
	now = time.Date(2026, 12, 21, 11, 20, 0, 0, cst)
	if err := svc.RecordUsage(ctx, 2, 500); err != nil {
		t.Fatalf("record: %v", err)
	}
	now = time.Date(2026, 12, 21, 11, 30, 0, 0, cst)

	// 每天：30 桶，最后两个桶分别 12-20 与 12-21。
	rec, env := getSpeechStats(t, router, "?granularity=day")
	if rec.Code != http.StatusOK || env.Code != 0 {
		t.Fatalf("day status=%d code=%d msg=%q", rec.Code, env.Code, env.Msg)
	}
	if env.Data.Granularity != "day" || len(env.Data.Buckets) != 30 {
		t.Fatalf("granularity=%q buckets=%d", env.Data.Granularity, len(env.Data.Buckets))
	}
	last := env.Data.Buckets[29]
	prev := env.Data.Buckets[28]
	if last.Key != "2026-12-21" || last.Count != 2 || last.DurationMS != 2000 || last.BillableSeconds != 3 {
		t.Fatalf("today bucket = %+v", last)
	}
	if prev.Key != "2026-12-20" || prev.Count != 1 || prev.DurationMS != 2000 || prev.BillableSeconds != 2 {
		t.Fatalf("yesterday bucket = %+v", prev)
	}
	if env.Data.Totals.Count != 3 || env.Data.Totals.DurationMS != 4000 || env.Data.Totals.BillableSeconds != 5 {
		t.Fatalf("totals = %+v", env.Data.Totals)
	}

	// 留空默认每时：24 桶。
	_, hourEnv := getSpeechStats(t, router, "")
	if hourEnv.Data.Granularity != "hour" || len(hourEnv.Data.Buckets) != 24 {
		t.Fatalf("default granularity=%q buckets=%d", hourEnv.Data.Granularity, len(hourEnv.Data.Buckets))
	}
	if hourEnv.Data.Totals.Count != 3 {
		t.Fatalf("hour totals count = %d, want 3", hourEnv.Data.Totals.Count)
	}

	// 每月 / 每年 桶数正确。
	_, monthEnv := getSpeechStats(t, router, "?granularity=month")
	if monthEnv.Data.Granularity != "month" || len(monthEnv.Data.Buckets) != 12 || monthEnv.Data.Totals.DurationMS != 4000 {
		t.Fatalf("month = %+v", monthEnv.Data)
	}
	_, yearEnv := getSpeechStats(t, router, "?granularity=year")
	if yearEnv.Data.Granularity != "year" || len(yearEnv.Data.Buckets) != 5 || yearEnv.Data.Totals.DurationMS != 4000 {
		t.Fatalf("year = %+v", yearEnv.Data)
	}
}

// TestSpeechStatsControllerErrors 校验非法粒度与未启用服务的错误映射。
func TestSpeechStatsControllerErrors(t *testing.T) {
	now := time.Date(2026, 12, 21, 11, 30, 0, 0, time.FixedZone("CST", 8*3600))
	router, _ := newSpeechStatsTestRouter(t, &now)

	rec, env := getSpeechStats(t, router, "?granularity=week")
	if rec.Code != http.StatusBadRequest || env.Code != responses.CodeInvalidArgument {
		t.Fatalf("invalid granularity status=%d code=%d", rec.Code, env.Code)
	}
	if env.Msg == "" {
		t.Fatal("invalid granularity should return a readable message")
	}

	// 未装配 speech 服务（nil）时给出明确提示而不是 500。
	gin.SetMode(gin.TestMode)
	nilRouter := gin.New()
	nilRouter.GET("/speech/stats", NewSpeechStatsController(nil).Stats)
	nilRec := httptest.NewRecorder()
	nilRouter.ServeHTTP(nilRec, httptest.NewRequest(http.MethodGet, "/speech/stats", nil))
	var nilEnv speechStatsEnvelope
	_ = json.Unmarshal(nilRec.Body.Bytes(), &nilEnv)
	if nilRec.Code != http.StatusBadRequest || nilEnv.Code != responses.CodeInvalidArgument {
		t.Fatalf("nil service status=%d code=%d", nilRec.Code, nilEnv.Code)
	}
}
