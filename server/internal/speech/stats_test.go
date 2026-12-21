package speech

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// cst 是测试用的东八区时区（与生产 TZ=Asia/Shanghai 一致，无夏令时）。
var cst = time.FixedZone("CST", 8*3600)

// newStatsFixture 创建带语音用量表的临时 SQLite 与可注入时间的 Service。
// now 指针由调用方修改，模拟不同时刻提交语音。
func newStatsFixture(t *testing.T, now *time.Time) *Service {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "speech-stats.db") + "?_pragma=busy_timeout(5000)"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return NewService(Config{
		APIKey:   func(context.Context) string { return "voice-key" },
		DB:       db,
		Location: cst,
		Now:      func() time.Time { return *now },
	})
}

// recordAt 以指定时间写入一条语音用量（模拟一次成功转写）。
func recordAt(t *testing.T, svc *Service, now *time.Time, at time.Time, userID uint, durationMS int) {
	t.Helper()
	*now = at
	if err := svc.RecordUsage(context.Background(), userID, durationMS); err != nil {
		t.Fatalf("record usage at %v: %v", at, err)
	}
}

// bucketByKey 按桶键取桶并返回下标，便于断言具体桶。
func bucketByKey(t *testing.T, stats UsageStats, key string) (int, UsageBucket) {
	t.Helper()
	for i, bucket := range stats.Buckets {
		if bucket.Key == key {
			return i, bucket
		}
	}
	t.Fatalf("bucket key %q not found in %v", key, keysOf(stats.Buckets))
	return -1, UsageBucket{}
}

// keysOf 列出所有桶键，仅用于测试失败信息。
func keysOf(buckets []UsageBucket) []string {
	out := make([]string, 0, len(buckets))
	for _, bucket := range buckets {
		out = append(out, bucket.Key)
	}
	return out
}

// TestRecordUsageBillableRounding 校验计费秒数向上取整规则、用户归属与时间记录。
func TestRecordUsageBillableRounding(t *testing.T) {
	now := time.Date(2026, 12, 21, 11, 30, 0, 0, cst)
	svc := newStatsFixture(t, &now)
	ctx := context.Background()

	cases := []struct {
		ms   int
		want int
	}{
		{ms: 1, want: 1},        // 不足 1 秒按 1 秒
		{ms: 999, want: 1},      // 不足 1 秒按 1 秒
		{ms: 1000, want: 1},     // 整秒不进位
		{ms: 1001, want: 2},     // 超过 1 秒进 2 秒
		{ms: 1500, want: 2},     // 1.5 秒进 2 秒
		{ms: 59999, want: 60},   // 差 1ms 满 60 秒仍按 60 秒
		{ms: 60000, want: 60},   // 整 60 秒
		{ms: 60001, want: 61},   // 超 1ms 进 61 秒
		{ms: 120000, want: 120}, // 单次上限 2 分钟
	}
	for i, tc := range cases {
		if err := svc.RecordUsage(ctx, uint(i+1), tc.ms); err != nil {
			t.Fatalf("record %dms: %v", tc.ms, err)
		}
	}
	// 0 或负数不记录，避免脏数据进统计。
	if err := svc.RecordUsage(ctx, 1, 0); err != nil {
		t.Fatalf("zero duration should be ignored: %v", err)
	}
	if err := svc.RecordUsage(ctx, 1, -5); err != nil {
		t.Fatalf("negative duration should be ignored: %v", err)
	}

	var rows []Usage
	if err := svc.cfg.DB.Order("id ASC").Find(&rows).Error; err != nil {
		t.Fatalf("query usage: %v", err)
	}
	if len(rows) != len(cases) {
		t.Fatalf("rows = %d, want %d", len(rows), len(cases))
	}
	for i, tc := range cases {
		row := rows[i]
		if row.UserID != uint(i+1) {
			t.Fatalf("row %d user = %d, want %d", i, row.UserID, i+1)
		}
		if row.DurationMS != tc.ms || row.BillableSeconds != tc.want {
			t.Fatalf("row %d = {ms:%d billable:%d}, want {ms:%d billable:%d}", i, row.DurationMS, row.BillableSeconds, tc.ms, tc.want)
		}
		if !row.CreatedAt.Equal(now) {
			t.Fatalf("row %d created_at = %v, want %v", i, row.CreatedAt, now)
		}
	}

	// DB 为 nil 时记录静默跳过（纯转写单测不配库）。
	var nilDB *Service
	if err := nilDB.RecordUsage(ctx, 1, 1000); err != nil {
		t.Fatalf("nil service record: %v", err)
	}
	noDB := NewService(Config{APIKey: func(context.Context) string { return "k" }})
	if err := noDB.RecordUsage(ctx, 1, 1000); err != nil {
		t.Fatalf("no-db record: %v", err)
	}
}

// TestStatsHourly 校验每时窗口：最近 24 小时、边界、空桶补零与合计。
func TestStatsHourly(t *testing.T) {
	now := time.Date(2026, 12, 21, 11, 30, 0, 0, cst)
	svc := newStatsFixture(t, &now)

	// 窗口为 2026-12-20 12:00 ~ 2026-12-21 11:00（含），共 24 桶。
	recordAt(t, svc, &now, time.Date(2026, 12, 20, 12, 0, 0, 0, cst), 1, 1000)   // 首个桶
	recordAt(t, svc, &now, time.Date(2026, 12, 20, 11, 59, 59, 0, cst), 1, 2000) // 窗口前 1 秒，应排除
	recordAt(t, svc, &now, time.Date(2026, 12, 21, 10, 10, 0, 0, cst), 2, 1500)  // 本小时前一小时
	recordAt(t, svc, &now, time.Date(2026, 12, 21, 11, 10, 0, 0, cst), 1, 2500)  // 所在小时
	recordAt(t, svc, &now, time.Date(2026, 12, 21, 11, 29, 0, 0, cst), 2, 500)   // 所在小时
	recordAt(t, svc, &now, time.Date(2026, 12, 21, 11, 59, 0, 0, cst), 3, 5000)  // 仍属所在小时，应计入
	now = time.Date(2026, 12, 21, 11, 30, 0, 0, cst)

	stats, err := svc.Stats(context.Background(), GranularityHour)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats.Granularity != GranularityHour || len(stats.Buckets) != 24 {
		t.Fatalf("granularity=%q buckets=%d", stats.Granularity, len(stats.Buckets))
	}
	if stats.Buckets[0].Key != "2026-12-20 12:00" || stats.Buckets[0].Label != "12:00" {
		t.Fatalf("first bucket = %+v", stats.Buckets[0])
	}
	last := stats.Buckets[23]
	if last.Key != "2026-12-21 11:00" || last.Label != "11:00" {
		t.Fatalf("last bucket = %+v", last)
	}
	// 首桶 1000ms / 1 秒；倒数第二桶（10:00）1500ms / 2 秒；末桶 2500+500+5000=8000ms / 3+1+5=9 秒。
	if stats.Buckets[0].Count != 1 || stats.Buckets[0].DurationMS != 1000 || stats.Buckets[0].BillableSeconds != 1 {
		t.Fatalf("bucket[0] = %+v", stats.Buckets[0])
	}
	prev := stats.Buckets[22]
	if prev.Count != 1 || prev.DurationMS != 1500 || prev.BillableSeconds != 2 {
		t.Fatalf("bucket[22] = %+v", prev)
	}
	if last.Count != 3 || last.DurationMS != 8000 || last.BillableSeconds != 9 {
		t.Fatalf("last bucket = %+v", last)
	}
	// 窗口前 1 秒的记录被排除：总 5 条、10500ms、12 秒。
	want := UsageTotals{Count: 5, DurationMS: 10500, BillableSeconds: 12}
	if stats.Totals != want {
		t.Fatalf("totals = %+v, want %+v", stats.Totals, want)
	}
	zeroCount := 0
	for _, b := range stats.Buckets {
		if b.Count == 0 {
			zeroCount++
		}
	}
	if zeroCount != 21 {
		t.Fatalf("zero buckets = %d, want 21", zeroCount)
	}
}

// TestStatsDailyTimezoneAndBoundary 校验每天窗口：最近 30 天、本地时区分桶（非 UTC）与边界。
func TestStatsDailyTimezoneAndBoundary(t *testing.T) {
	now := time.Date(2026, 12, 21, 11, 30, 0, 0, cst)
	svc := newStatsFixture(t, &now)

	// 窗口为 2026-11-22 00:00 ~ 2026-12-21（含），共 30 桶。
	recordAt(t, svc, &now, time.Date(2026, 11, 22, 0, 0, 0, 0, cst), 1, 1000)    // 首日 0 点（含）
	recordAt(t, svc, &now, time.Date(2026, 11, 21, 23, 59, 59, 0, cst), 1, 2000) // 窗口前 1 秒（排除）
	recordAt(t, svc, &now, time.Date(2026, 12, 20, 23, 59, 59, 0, cst), 1, 3000) // 昨天最后一秒
	recordAt(t, svc, &now, time.Date(2026, 12, 21, 0, 30, 0, 0, cst), 2, 2000)   // 今天 00:30（UTC 仍是 12-20，必须归今天）
	recordAt(t, svc, &now, time.Date(2026, 12, 21, 10, 0, 0, 0, cst), 1, 500)    // 今天
	recordAt(t, svc, &now, time.Date(2026, 12, 21, 11, 29, 0, 0, cst), 2, 600)   // 今天

	stats, err := svc.Stats(context.Background(), GranularityDay)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if len(stats.Buckets) != 30 {
		t.Fatalf("buckets = %d, want 30", len(stats.Buckets))
	}
	if stats.Buckets[0].Key != "2026-11-22" || stats.Buckets[0].Label != "11-22" {
		t.Fatalf("first bucket = %+v", stats.Buckets[0])
	}
	last := stats.Buckets[29]
	if last.Key != "2026-12-21" || last.Label != "12-21" {
		t.Fatalf("last bucket = %+v", last)
	}
	if stats.Buckets[0].Count != 1 || stats.Buckets[0].DurationMS != 1000 {
		t.Fatalf("first day bucket = %+v", stats.Buckets[0])
	}
	// 12-20 桶：昨天 23:59:59 一条。
	_, yesterday := bucketByKey(t, stats, "2026-12-20")
	if yesterday.Count != 1 || yesterday.DurationMS != 3000 || yesterday.BillableSeconds != 3 {
		t.Fatalf("yesterday bucket = %+v", yesterday)
	}
	// 12-21 桶：00:30 + 10:00 + 11:29 三条，共 3100ms，计费 2+1+1=4 秒。
	if last.Count != 3 || last.DurationMS != 3100 || last.BillableSeconds != 4 {
		t.Fatalf("today bucket = %+v", last)
	}
	want := UsageTotals{Count: 5, DurationMS: 7100, BillableSeconds: 8}
	if stats.Totals != want {
		t.Fatalf("totals = %+v, want %+v", stats.Totals, want)
	}
}

// TestStatsMonthlyAndYearly 校验每月（12 个月）与每年（5 年）窗口及边界。
func TestStatsMonthlyAndYearly(t *testing.T) {
	t.Run("month", func(t *testing.T) {
		now := time.Date(2026, 12, 21, 11, 30, 0, 0, cst)
		svc := newStatsFixture(t, &now)
		// 窗口 2026-01 ~ 2026-12。
		recordAt(t, svc, &now, time.Date(2026, 1, 1, 0, 0, 0, 0, cst), 1, 1000)      // 首月 0 点
		recordAt(t, svc, &now, time.Date(2025, 12, 31, 23, 59, 59, 0, cst), 1, 9000) // 窗口前（排除）
		recordAt(t, svc, &now, time.Date(2026, 6, 15, 12, 0, 0, 0, cst), 2, 2500)
		recordAt(t, svc, &now, time.Date(2026, 12, 21, 9, 0, 0, 0, cst), 1, 1500)
		stats, err := svc.Stats(context.Background(), GranularityMonth)
		if err != nil {
			t.Fatalf("stats: %v", err)
		}
		if len(stats.Buckets) != 12 {
			t.Fatalf("buckets = %d, want 12", len(stats.Buckets))
		}
		if stats.Buckets[0].Key != "2026-01" || stats.Buckets[0].Label != "2026-01" || stats.Buckets[11].Key != "2026-12" {
			t.Fatalf("month keys = %v", keysOf(stats.Buckets))
		}
		_, jan := bucketByKey(t, stats, "2026-01")
		_, jun := bucketByKey(t, stats, "2026-06")
		_, dec := bucketByKey(t, stats, "2026-12")
		if jan.Count != 1 || jan.DurationMS != 1000 {
			t.Fatalf("jan = %+v", jan)
		}
		if jun.Count != 1 || jun.DurationMS != 2500 || jun.BillableSeconds != 3 {
			t.Fatalf("jun = %+v", jun)
		}
		if dec.Count != 1 || dec.DurationMS != 1500 || dec.BillableSeconds != 2 {
			t.Fatalf("dec = %+v", dec)
		}
		want := UsageTotals{Count: 3, DurationMS: 5000, BillableSeconds: 6}
		if stats.Totals != want {
			t.Fatalf("totals = %+v, want %+v", stats.Totals, want)
		}
	})

	t.Run("year", func(t *testing.T) {
		now := time.Date(2026, 12, 21, 11, 30, 0, 0, cst)
		svc := newStatsFixture(t, &now)
		// 窗口 2022 ~ 2026。
		recordAt(t, svc, &now, time.Date(2022, 1, 1, 0, 0, 0, 0, cst), 1, 1000)      // 首年 0 点
		recordAt(t, svc, &now, time.Date(2021, 12, 31, 23, 59, 59, 0, cst), 1, 9000) // 窗口前（排除）
		recordAt(t, svc, &now, time.Date(2024, 5, 5, 8, 0, 0, 0, cst), 2, 2500)
		recordAt(t, svc, &now, time.Date(2026, 12, 21, 9, 0, 0, 0, cst), 1, 500)
		stats, err := svc.Stats(context.Background(), GranularityYear)
		if err != nil {
			t.Fatalf("stats: %v", err)
		}
		if len(stats.Buckets) != 5 {
			t.Fatalf("buckets = %d, want 5", len(stats.Buckets))
		}
		if stats.Buckets[0].Key != "2022" || stats.Buckets[4].Key != "2026" {
			t.Fatalf("year keys = %v", keysOf(stats.Buckets))
		}
		_, y2022 := bucketByKey(t, stats, "2022")
		_, y2024 := bucketByKey(t, stats, "2024")
		_, y2026 := bucketByKey(t, stats, "2026")
		if y2022.Count != 1 || y2022.DurationMS != 1000 {
			t.Fatalf("2022 = %+v", y2022)
		}
		if y2024.Count != 1 || y2024.DurationMS != 2500 || y2024.BillableSeconds != 3 {
			t.Fatalf("2024 = %+v", y2024)
		}
		if y2026.Count != 1 || y2026.DurationMS != 500 || y2026.BillableSeconds != 1 {
			t.Fatalf("2026 = %+v", y2026)
		}
		want := UsageTotals{Count: 3, DurationMS: 4000, BillableSeconds: 5}
		if stats.Totals != want {
			t.Fatalf("totals = %+v, want %+v", stats.Totals, want)
		}
	})
}

// TestStatsAggregatesAllUsers 校验统计是系统级合计，多用户记录都会计入。
func TestStatsAggregatesAllUsers(t *testing.T) {
	now := time.Date(2026, 12, 21, 11, 30, 0, 0, cst)
	svc := newStatsFixture(t, &now)
	recordAt(t, svc, &now, time.Date(2026, 12, 21, 9, 0, 0, 0, cst), 1, 1000)
	recordAt(t, svc, &now, time.Date(2026, 12, 21, 9, 5, 0, 0, cst), 2, 2000)
	recordAt(t, svc, &now, time.Date(2026, 12, 21, 10, 0, 0, 0, cst), 3, 3000)
	now = time.Date(2026, 12, 21, 11, 30, 0, 0, cst)
	stats, err := svc.Stats(context.Background(), GranularityDay)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	want := UsageTotals{Count: 3, DurationMS: 6000, BillableSeconds: 6}
	if stats.Totals != want {
		t.Fatalf("totals = %+v, want %+v", stats.Totals, want)
	}
}

// TestStatsErrors 校验非法粒度、未装配 DB 与 nil Service 的错误行为。
func TestStatsErrors(t *testing.T) {
	now := time.Date(2026, 12, 21, 11, 30, 0, 0, cst)
	svc := newStatsFixture(t, &now)
	if _, err := svc.Stats(context.Background(), "week"); !errors.Is(err, ErrInvalidGranularity) {
		t.Fatalf("invalid granularity err = %v", err)
	}
	noDB := NewService(Config{APIKey: func(context.Context) string { return "k" }})
	if _, err := noDB.Stats(context.Background(), GranularityDay); !errors.Is(err, ErrUsageUnavailable) {
		t.Fatalf("no-db stats err = %v", err)
	}
	var nilSvc *Service
	if _, err := nilSvc.Stats(context.Background(), GranularityDay); !errors.Is(err, ErrUsageUnavailable) {
		t.Fatalf("nil service stats err = %v", err)
	}
}
