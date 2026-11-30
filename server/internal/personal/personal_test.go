package personal

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"

	"deeptalk/internal/user"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// newTestService 建内存库并返回服务与两个用户（A 为免费版，B 为专业版）。
func newTestService(t *testing.T) (*Service, *user.User, *user.User) {
	t.Helper()
	// 每个测试用独立内存库，避免用例之间互相污染
	dsn := "file:" + t.Name() + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	// 本包不落库用户（users 表属于 user 模块），只用到 ID 与套餐字段
	a := &user.User{ID: 1, Email: "a@deeptalk.local", Plan: user.PlanFree}
	b := &user.User{ID: 2, Email: "b@deeptalk.local", Plan: user.PlanPro}
	return NewService(db, false), a, b
}

// TestMCPServerQuota 免费版最多 5 个，专业版不限。
func TestMCPServerQuota(t *testing.T) {
	svc, free, pro := newTestService(t)
	ctx := context.Background()
	for i := 0; i < FreeMCPLimit; i++ {
		name := fmt.Sprintf("s%d", i)
		if _, err := svc.CreateMCPServer(ctx, free, MCPServerInput{Name: name, URL: "https://example.com/mcp"}); err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}
	if _, err := svc.CreateMCPServer(ctx, free, MCPServerInput{Name: "extra", URL: "https://example.com/mcp"}); !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("6th server should exceed free quota, got %v", err)
	}
	// 专业版不受限
	for i := 0; i < FreeMCPLimit+2; i++ {
		name := fmt.Sprintf("p%d", i)
		if _, err := svc.CreateMCPServer(ctx, pro, MCPServerInput{Name: name, URL: "https://example.com/mcp"}); err != nil {
			t.Fatalf("pro create %d: %v", i, err)
		}
	}
}

// TestSkillQuota 免费版最多 10 个 Skill。
func TestSkillQuota(t *testing.T) {
	svc, free, _ := newTestService(t)
	ctx := context.Background()
	zipData := buildSkillZip(t, "demo", "# 说明\n\n这是技能正文。")
	for i := 0; i < FreeSkillLimit; i++ {
		if _, err := svc.CreateSkill(ctx, free, "demo.zip", zipData); err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}
	if _, err := svc.CreateSkill(ctx, free, "demo.zip", zipData); !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("11th skill should exceed free quota, got %v", err)
	}
}

// TestUserIsolation A 用户不能读、改、删 B 用户的记录。
func TestUserIsolation(t *testing.T) {
	svc, a, b := newTestService(t)
	ctx := context.Background()
	item, err := svc.CreateMCPServer(ctx, b, MCPServerInput{Name: "b-only", URL: "https://example.com/mcp"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := svc.UpdateMCPServer(ctx, a.ID, item.ID, MCPServerInput{Name: "hijack"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-user update should fail, got %v", err)
	}
	if err := svc.DeleteMCPServer(ctx, a.ID, item.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-user delete should fail, got %v", err)
	}
	if list, _ := svc.ListMCPServers(ctx, a.ID); len(list) != 0 {
		t.Fatalf("user A should see nothing, got %d", len(list))
	}
}

// TestDisabledServerNotInTools 关闭开关后不参与工具汇总。
func TestDisabledServerNotInTools(t *testing.T) {
	svc, a, _ := newTestService(t)
	ctx := context.Background()
	off := false
	item, err := svc.CreateMCPServer(ctx, a, MCPServerInput{Name: "off", URL: "https://example.com/mcp", Enabled: &off})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if item.Enabled {
		t.Fatal("enabled should be false")
	}
	if tools := svc.UserTools(ctx, a.ID); len(tools) != 0 {
		t.Fatalf("disabled server must not expose tools, got %d", len(tools))
	}
}

// TestDeleteIsPhysical 删除后数据库不留行。
func TestDeleteIsPhysical(t *testing.T) {
	svc, a, _ := newTestService(t)
	ctx := context.Background()
	item, err := svc.CreateMCPServer(ctx, a, MCPServerInput{Name: "gone", URL: "https://example.com/mcp"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := svc.DeleteMCPServer(ctx, a.ID, item.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if list, _ := svc.ListMCPServers(ctx, a.ID); len(list) != 0 {
		t.Fatalf("row should be physically deleted, got %d", len(list))
	}
}

// TestValidateEndpointRejectsPrivate 私网与本机地址必须被拒绝（SSRF 防护）。
func TestValidateEndpointRejectsPrivate(t *testing.T) {
	for _, raw := range []string{
		"http://127.0.0.1/mcp",
		"http://localhost/mcp",
		"http://10.1.2.3/mcp",
		"http://192.168.1.1/mcp",
		"ftp://example.com/mcp",
	} {
		if err := ValidateEndpoint(raw, false); err == nil {
			t.Fatalf("%q should be rejected", raw)
		}
	}
	if err := ValidateEndpoint("http://example.com/mcp", true); err == nil {
		t.Fatal("prod must require https")
	}
}

// TestParseSkillZip 从 zip 里取出 SKILL.md 与 front matter 描述。
func TestParseSkillZip(t *testing.T) {
	data := buildSkillZip(t, "weather", "---\ndescription: 查天气\n---\n\n使用该技能查询天气。")
	parsed, err := parseSkillZip(data)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if parsed.name != "weather" {
		t.Fatalf("name = %q", parsed.name)
	}
	if parsed.description != "查天气" {
		t.Fatalf("description = %q", parsed.description)
	}
	if parsed.content == "" || parsed.fileCount == 0 {
		t.Fatalf("content/fileCount wrong: %+v", parsed)
	}
}

// TestParseSkillZipRejects 没有 markdown 的 zip 必须被拒绝。
func TestParseSkillZipRejects(t *testing.T) {
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	file, _ := writer.Create("readme.txt")
	_, _ = file.Write([]byte("no markdown here"))
	_ = writer.Close()
	if _, err := parseSkillZip(buf.Bytes()); err == nil {
		t.Fatal("zip without markdown must be rejected")
	}
}

// buildSkillZip 造一个包含 SKILL.md 的 zip。
func buildSkillZip(t *testing.T, dir, content string) []byte {
	t.Helper()
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	file, err := writer.Create(dir + "/SKILL.md")
	if err != nil {
		t.Fatalf("zip create: %v", err)
	}
	if _, err := file.Write([]byte(content)); err != nil {
		t.Fatalf("zip write: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}
