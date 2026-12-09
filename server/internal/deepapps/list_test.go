package deepapps

import (
	"errors"
	"testing"
)

// TestParseAppListShapes 覆盖 deepapps 可能返回的几种形状。
// 目的：字段名与包一层 / 两层的差异都不能让前端看不到应用。
func TestParseAppListShapes(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want int
	}{
		{
			name: "apps 包裹",
			raw:  `{"apps":[{"app_id":"app_1","name":"番茄钟","kind":"static","status":"running","revision":3}]}`,
			want: 1,
		},
		{
			name: "顶层数组",
			raw:  `[{"id":"app_1","title":"番茄钟","state":"RUNNING"}]`,
			want: 1,
		},
		{
			name: "data.items 两层",
			raw:  `{"data":{"items":[{"app_id":"app_1"},{"app_id":"app_2"}]}}`,
			want: 2,
		},
	}

	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			got, err := ParseAppList(item.raw)
			if err != nil {
				t.Fatalf("解析失败: %v", err)
			}
			if len(got) != item.want {
				t.Fatalf("数量不对：期望 %d，实际 %d", item.want, len(got))
			}
			for _, app := range got {
				if app.AppID == "" {
					t.Fatal("AppID 不能为空")
				}
				if app.URL != "/apps/"+app.AppID+"/" {
					t.Fatalf("URL 未归一化: %q", app.URL)
				}
				if app.Status != "" && app.Status != "running" {
					t.Fatalf("状态未转小写: %q", app.Status)
				}
			}
		})
	}
}

// TestParseAppListFieldFallbacks 验证字段名差异与缺失时的兜底。
func TestParseAppListFieldFallbacks(t *testing.T) {
	raw := `{"apps":[
		{"app_id":"app_1","access_url":"https://deeptalk.peon.top/apps/app_1","container":{"ip":"10.0.0.5","port":8080},"revision":"7"},
		{"name":"没有 ID 的行"},
		"不是对象"
	]}`
	got, err := ParseAppList(raw)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("没有 app_id 的行应被跳过，实际 %d 条", len(got))
	}
	app := got[0]
	if app.URL != "/apps/app_1/" {
		t.Fatalf("完整链接未收敛成相对路径: %q", app.URL)
	}
	if app.Detail != "10.0.0.5:8080" {
		t.Fatalf("容器信息不对: %q", app.Detail)
	}
	if app.Revision != 7 {
		t.Fatalf("字符串版本号未解析: %d", app.Revision)
	}
	if app.Name != "app_1" {
		t.Fatalf("缺名字时应回退到 ID: %q", app.Name)
	}
}

// TestParseAppListRejectsGarbage 验证无法识别时返回明确错误，而不是静默空列表。
func TestParseAppListRejectsGarbage(t *testing.T) {
	for _, raw := range []string{"", "   ", "不是 JSON", `{"ok":true}`, `{"apps":"nope"}`} {
		if _, err := ParseAppList(raw); !errors.Is(err, ErrNoAppList) {
			t.Fatalf("输入 %q 应返回 ErrNoAppList，实际 %v", raw, err)
		}
	}
}
