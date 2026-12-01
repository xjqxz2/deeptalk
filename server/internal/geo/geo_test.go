package geo

import (
	"context"
	"testing"
)

// TestIsPublicIP 私网/本机地址不应该被拿去做定位查询。
func TestIsPublicIP(t *testing.T) {
	for _, raw := range []string{"127.0.0.1", "::1", "10.1.2.3", "192.168.1.5", "172.16.0.9", "", "not-an-ip"} {
		if IsPublicIP(raw) != nil {
			t.Fatalf("%q should not be treated as public", raw)
		}
	}
	if IsPublicIP("114.114.114.114") == nil {
		t.Fatal("public IP should pass")
	}
}

// TestLookupChina 国内 IP 应解析出中文省市，并带上中国时区。
func TestLookupChina(t *testing.T) {
	svc := NewService(Options{})
	loc, ok := svc.Lookup(context.Background(), "114.114.114.114")
	if !ok {
		t.Fatal("expected a hit for a public IP")
	}
	if loc.Country != "中国" {
		t.Fatalf("country = %q, want 中国", loc.Country)
	}
	if loc.Province() != "江苏省" {
		t.Fatalf("province = %q", loc.Province())
	}
	if loc.City != "南京市" {
		t.Fatalf("city = %q", loc.City)
	}
	if loc.Timezone != ChinaTimezone {
		t.Fatalf("timezone = %q", loc.Timezone)
	}
}

// TestLookupFallback 私网地址与非法 IP 走兜底且不 panic。
func TestLookupFallback(t *testing.T) {
	fallback := Location{City: "本地"}
	svc := NewService(Options{Fallback: fallback})
	if loc, ok := svc.Lookup(context.Background(), "192.168.1.1"); ok || loc.City != "本地" {
		t.Fatalf("private ip should return fallback, got %+v ok=%v", loc, ok)
	}
	if loc, ok := svc.Lookup(context.Background(), "not-an-ip"); ok || loc.City != "本地" {
		t.Fatalf("invalid ip should return fallback, got %+v ok=%v", loc, ok)
	}
}

// TestParseRegion 校验 region 字符串解析与 0 占位清理。
func TestParseRegion(t *testing.T) {
	loc := parseRegion("中国|浙江省|宁波市|电信|CN")
	if loc.Country != "中国" || loc.Region != "浙江省" || loc.City != "宁波市" || loc.ISP != "电信" {
		t.Fatalf("parse failed: %+v", loc)
	}
	if loc.Timezone != ChinaTimezone {
		t.Fatalf("china should get Asia/Shanghai, got %q", loc.Timezone)
	}
	// 海外数据缺字段时用 0 占位，应转成空串
	overseas := parseRegion("United States|California|0|0|US")
	if overseas.City != "" || overseas.ISP != "" {
		t.Fatalf("0 placeholders should be cleared: %+v", overseas)
	}
	if overseas.Timezone != "" {
		t.Fatalf("overseas should not get China timezone: %q", overseas.Timezone)
	}
}

// TestDisplayAndLabel 展示文案：优先城市，其次省份。
func TestDisplayAndLabel(t *testing.T) {
	loc := Location{Country: "中国", Region: "浙江省", City: "宁波市"}
	if got := loc.Display(); got != "中国 浙江省 宁波市" {
		t.Fatalf("display = %q", got)
	}
	if got := loc.Label(); got != "宁波市" {
		t.Fatalf("label = %q", got)
	}
	provinceOnly := Location{Country: "中国", Region: "浙江省"}
	if got := provinceOnly.Label(); got != "浙江省" {
		t.Fatalf("label without city = %q", got)
	}
}
