package deepapps

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"deeptalk/internal/mcp"
)

// fakeSession 记录调用次数，用来验证会话复用与重连。
type fakeSession struct {
	mu     sync.Mutex
	owner  string
	calls  int
	closed bool
	fail   bool
}

func (f *fakeSession) Tools() []mcp.ToolInfo {
	return []mcp.ToolInfo{{Name: "app_list", Description: "列出应用"}}
}

func (f *fakeSession) CallTool(_ context.Context, name string, _ any) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.fail {
		return "", errors.New("session gone")
	}
	return `{"tool":"` + name + `"}`, nil
}

func (f *fakeSession) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	return nil
}

func (f *fakeSession) state() (int, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls, f.closed
}

// newTestService 构造一个不连真实 deepapps 的服务，dial 换成假实现。
func newTestService(t *testing.T) (*Service, *[]string, map[string]*fakeSession) {
	t.Helper()
	var (
		mu    sync.Mutex
		order []string
		byOwn = make(map[string]*fakeSession)
	)
	svc := &Service{
		cfg: Config{
			Endpoint: "http://127.0.0.1:1/mcp",
			Key:      "test",
			Timeout:  time.Second,
			IdleTTL:  30 * time.Minute,
		},
		log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		sessions: make(map[uint]*entry),
		now:      time.Now,
	}
	svc.dial = func(_ context.Context, owner string) (Session, error) {
		mu.Lock()
		defer mu.Unlock()
		order = append(order, owner)
		sess := &fakeSession{owner: owner}
		byOwn[owner] = sess
		return sess, nil
	}
	return svc, &order, byOwn
}

// TestSessionIsolation 验证不同用户拿到不同会话、同一用户复用同一条。
func TestSessionIsolation(t *testing.T) {
	svc, order, byOwn := newTestService(t)
	defer svc.Close()
	ctx := context.Background()

	if _, err := svc.CallTool(ctx, 7, "app_list", nil); err != nil {
		t.Fatalf("用户 7 调用失败: %v", err)
	}
	if _, err := svc.CallTool(ctx, 7, "app_list", nil); err != nil {
		t.Fatalf("用户 7 第二次调用失败: %v", err)
	}
	if _, err := svc.CallTool(ctx, 9, "app_list", nil); err != nil {
		t.Fatalf("用户 9 调用失败: %v", err)
	}

	if len(*order) != 2 {
		t.Fatalf("应该只握手两次（每用户一次），实际 %d 次: %v", len(*order), *order)
	}
	if (*order)[0] != "7" || (*order)[1] != "9" {
		t.Fatalf("owner 头不对: %v", *order)
	}
	// 同一用户两次调用必须落在同一条会话上
	if calls, _ := byOwn["7"].state(); calls != 2 {
		t.Fatalf("用户 7 的会话调用次数应为 2，实际 %d", calls)
	}
}

// TestRetryOnceAfterSessionLost 验证会话失效时丢弃重连并重试一次。
func TestRetryOnceAfterSessionLost(t *testing.T) {
	svc, order, byOwn := newTestService(t)
	defer svc.Close()
	ctx := context.Background()

	if _, err := svc.CallTool(ctx, 3, "app_list", nil); err != nil {
		t.Fatalf("首次调用失败: %v", err)
	}
	byOwn["3"].mu.Lock()
	byOwn["3"].fail = true
	byOwn["3"].mu.Unlock()

	if _, err := svc.CallTool(ctx, 3, "app_list", nil); err != nil {
		t.Fatalf("重连后应该成功，实际: %v", err)
	}
	if len(*order) != 2 {
		t.Fatalf("应该重连一次（共两次握手），实际 %d 次", len(*order))
	}
}

// TestIdleSessionsRecycled 验证空闲超时的会话会被回收。
func TestIdleSessionsRecycled(t *testing.T) {
	svc, _, byOwn := newTestService(t)
	defer svc.Close()
	ctx := context.Background()

	if _, err := svc.CallTool(ctx, 5, "app_list", nil); err != nil {
		t.Fatalf("调用失败: %v", err)
	}
	// 先持有旧会话的指针：重连后 map 里会被换成新会话
	stale := byOwn["5"]

	// 把时间往后拨两小时，触发扫描
	base := time.Now()
	svc.now = func() time.Time { return base.Add(2 * time.Hour) }
	if _, err := svc.CallTool(ctx, 5, "app_list", nil); err != nil {
		t.Fatalf("回收后重连失败: %v", err)
	}

	svc.mu.Lock()
	size := len(svc.sessions)
	svc.mu.Unlock()
	if size != 1 {
		t.Fatalf("回收后应只剩 1 条会话，实际 %d", size)
	}
	// 旧会话必须被关闭
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if _, closed := stale.state(); closed {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, closed := stale.state(); !closed {
		t.Fatal("空闲会话没有被关闭")
	}
}

// TestToolsCachedAcrossUsers 验证工具目录只取一次并复用。
func TestToolsCachedAcrossUsers(t *testing.T) {
	svc, order, _ := newTestService(t)
	defer svc.Close()
	ctx := context.Background()

	if got := svc.Tools(ctx, 1); len(got) != 1 || got[0].Name != "app_list" {
		t.Fatalf("工具目录不对: %v", got)
	}
	svc.Tools(ctx, 2)
	if len(*order) != 1 {
		t.Fatalf("工具目录缓存后不该再为新用户握手，实际 %d 次", len(*order))
	}
}
