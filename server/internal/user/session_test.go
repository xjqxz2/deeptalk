package user

import (
	"context"
	"testing"
	"time"
)

// TestSessionSlidingRenewal 活跃用户的会话应滑动续期：7 天从最近一次活动重新计算。
func TestSessionSlidingRenewal(t *testing.T) {
	svc, _, db := newTestService(t)
	ctx := context.Background()

	u, token, err := svc.Register(ctx, RegisterInput{Email: "slide@deeptalk.local", Password: "Slide1234"}, RequestMeta{})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	_ = u

	// 测试环境 TTL 是 1 小时：把剩余压到 20 分钟（< TTL 一半），下一次请求应触发续期
	soon := time.Now().Add(20 * time.Minute)
	if err := db.Model(&Session{}).Where("user_id = ?", u.ID).Update("expires_at", soon).Error; err != nil {
		t.Fatalf("shrink session: %v", err)
	}

	_, renewed, err := svc.Authenticate(ctx, token)
	if err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	if !renewed {
		t.Fatal("session should be renewed when less than half the TTL remains")
	}

	var session Session
	if err := db.Where("user_id = ?", u.ID).First(&session).Error; err != nil {
		t.Fatalf("reload session: %v", err)
	}
	// 续期后应回到接近完整 TTL（测试里是 1 小时）
	if remaining := time.Until(session.ExpiresAt); remaining < 50*time.Minute {
		t.Fatalf("renewed expiry = %v, want about the full TTL", remaining)
	}
}

// TestSessionNoRenewalWhenFresh 剩余有效期充足时不写库，避免每个请求一次 UPDATE。
func TestSessionNoRenewalWhenFresh(t *testing.T) {
	svc, _, db := newTestService(t)
	ctx := context.Background()
	u, token, err := svc.Register(ctx, RegisterInput{Email: "fresh@deeptalk.local", Password: "Fresh1234"}, RequestMeta{})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	var before Session
	if err := db.Where("user_id = ?", u.ID).First(&before).Error; err != nil {
		t.Fatalf("load: %v", err)
	}
	if _, renewed, err := svc.Authenticate(ctx, token); err != nil || renewed {
		t.Fatalf("fresh session should not be renewed (renewed=%v err=%v)", renewed, err)
	}
	var after Session
	if err := db.Where("user_id = ?", u.ID).First(&after).Error; err != nil {
		t.Fatalf("reload: %v", err)
	}
	if !after.ExpiresAt.Equal(before.ExpiresAt) {
		t.Fatalf("expiry changed on a fresh session: %v -> %v", before.ExpiresAt, after.ExpiresAt)
	}
}

// TestSessionExpiresWhenIdle 超过 7 天没有任何活动，会话必须失效。
func TestSessionExpiresWhenIdle(t *testing.T) {
	svc, _, db := newTestService(t)
	ctx := context.Background()
	u, token, err := svc.Register(ctx, RegisterInput{Email: "idle@deeptalk.local", Password: "Idle12345"}, RequestMeta{})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	past := time.Now().Add(-time.Minute)
	if err := db.Model(&Session{}).Where("user_id = ?", u.ID).Update("expires_at", past).Error; err != nil {
		t.Fatalf("expire session: %v", err)
	}
	if _, _, err := svc.Authenticate(ctx, token); err == nil {
		t.Fatal("expired session must be rejected")
	}
}

// TestSessionRenewalKeepsRevocation 续期不能复活已撤销的会话。
func TestSessionRenewalKeepsRevocation(t *testing.T) {
	svc, _, db := newTestService(t)
	ctx := context.Background()
	u, token, err := svc.Register(ctx, RegisterInput{Email: "revoked@deeptalk.local", Password: "Revoked123"}, RequestMeta{})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	now := time.Now()
	if err := db.Model(&Session{}).Where("user_id = ?", u.ID).Update("revoked_at", now).Error; err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if _, _, err := svc.Authenticate(ctx, token); err == nil {
		t.Fatal("revoked session must stay invalid")
	}
}
