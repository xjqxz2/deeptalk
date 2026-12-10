package push

import (
	"sync"
	"time"
)

// presenceTTL 是「不在前台」标记的有效期。
//
// 用户切后台后我们只收到一次 beacon，之后页面被挂起、不会再发任何东西。
// 所以这个标记要能撑一段时间：生成通常几十秒到几分钟，取 30 分钟足够，
// 又不会因为一次忘记切回来就永远以为用户不在。
const presenceTTL = 30 * time.Minute

// Presence 记录每个用户当前是否在前台。
//
// 为什么不直接用「有没有 SSE 订阅者」判断：手机切后台后连接可能仍然挂着，
// 服务端照样有订阅者，但实际上用户看不到——这正是需要通知的场景。
// 所以以客户端显式上报的可见性为准。
type Presence struct {
	mu     sync.RWMutex
	hidden map[uint]time.Time // 用户 → 切到后台的时间
}

// NewPresence 创建可见性记录。
func NewPresence() *Presence {
	return &Presence{hidden: make(map[uint]time.Time)}
}

// SetHidden 记录用户是否在后台。
func (p *Presence) SetHidden(userID uint, hidden bool) {
	if p == nil || userID == 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if hidden {
		p.hidden[userID] = time.Now()
		return
	}
	delete(p.hidden, userID)
}

// Hidden 判断用户此刻是否不在前台（超过 TTL 的标记按前台处理）。
func (p *Presence) Hidden(userID uint) bool {
	if p == nil || userID == 0 {
		return false
	}
	p.mu.RLock()
	at, ok := p.hidden[userID]
	p.mu.RUnlock()
	if !ok {
		return false
	}
	if time.Since(at) > presenceTTL {
		p.mu.Lock()
		delete(p.hidden, userID)
		p.mu.Unlock()
		return false
	}
	return true
}
