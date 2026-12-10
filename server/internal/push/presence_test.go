package push

import (
	"testing"
	"time"
)

// TestPresenceTracksHidden 验证可见性判定的基本语义。
func TestPresenceTracksHidden(t *testing.T) {
	p := NewPresence()
	if p.Hidden(1) {
		t.Fatal("默认应当视为在前台")
	}
	p.SetHidden(1, true)
	if !p.Hidden(1) {
		t.Fatal("切到后台后应当判定为不在前台")
	}
	p.SetHidden(1, false)
	if p.Hidden(1) {
		t.Fatal("回到前台后应当清除标记")
	}
}

// TestPresenceExpires 过期的「不在前台」要自动失效。
// 否则用户切走一次忘了回来，之后每次都收到通知。
func TestPresenceExpires(t *testing.T) {
	p := NewPresence()
	p.SetHidden(2, true)
	// 手动把时间往前挪，模拟超过 TTL
	p.mu.Lock()
	p.hidden[2] = time.Now().Add(-presenceTTL - time.Minute)
	p.mu.Unlock()
	if p.Hidden(2) {
		t.Fatal("超过 TTL 的标记应当失效")
	}
}

// TestPresenceUserIsolation 不同用户互不影响。
func TestPresenceUserIsolation(t *testing.T) {
	p := NewPresence()
	p.SetHidden(10, true)
	if p.Hidden(11) {
		t.Fatal("别的用户不应受影响")
	}
}

// TestPresenceNilSafe 未启用通知时不能 panic。
func TestPresenceNilSafe(t *testing.T) {
	var p *Presence
	p.SetHidden(1, true)
	if p.Hidden(1) {
		t.Fatal("nil 时应返回 false")
	}
}
