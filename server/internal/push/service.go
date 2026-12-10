package push

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
	"gorm.io/gorm"

	"deeptalk/internal/provider"
)

// 业务错误。
var (
	ErrDisabled  = errors.New("通知功能未启用")
	ErrNoVAPID   = errors.New("推送密钥未初始化")
	ErrBadInput  = errors.New("订阅参数不合法")
	ErrNoContent = errors.New("没有需要通知的内容")
)

// Payload 是推给浏览器的通知内容，Service Worker 直接用它渲染。
type Payload struct {
	Title string `json:"title"`          // 标题：通常是会话标题
	Body  string `json:"body"`           // 正文：回答的前若干个字
	URL   string `json:"url,omitempty"`  // 点通知跳转的地址（会话页）
	Tag   string `json:"tag,omitempty"`  // 同一会话用同一个 tag，避免堆积一屏通知
	Icon  string `json:"icon,omitempty"` // 图标
}

// Config 描述推送配置。
type Config struct {
	// Secret 用于加密 VAPID 私钥，与厂商密钥同一把（DEEPTALK_SECRET）。
	Secret string
	// Subject 是 VAPID 的 sub 字段，必须是 mailto: 或 https: 地址。
	// 推送服务会用它在我们出问题时联系运维；格式不合法 VAPID 签名会直接被拒。
	Subject string
}

// Service 负责订阅管理与推送发送。
type Service struct {
	db     *gorm.DB
	cfg    Config
	log    *slog.Logger
	client *http.Client

	mu   sync.Mutex
	keys *Keys // 缓存，避免每次推送都读库解密
}

// NewService 创建推送服务。
func NewService(db *gorm.DB, cfg Config, log *slog.Logger) *Service {
	if strings.TrimSpace(cfg.Subject) == "" {
		cfg.Subject = "mailto:noreply@example.com"
	}
	// sub 必须是 mailto: 或 https:，否则推送服务会拒绝
	if !strings.HasPrefix(cfg.Subject, "mailto:") && !strings.HasPrefix(cfg.Subject, "https://") {
		cfg.Subject = "mailto:" + cfg.Subject
	}
	return &Service{
		db:     db,
		cfg:    cfg,
		log:    log,
		client: &http.Client{Timeout: 10 * time.Second},
	}
}

// PublicKey 返回给前端订阅用的 VAPID 公钥；未初始化时先初始化。
func (s *Service) PublicKey(ctx context.Context) (string, error) {
	keys, err := s.ensureKeys(ctx)
	if err != nil {
		return "", err
	}
	return keys.PublicKey, nil
}

// ensureKeys 读密钥，没有就生成一对存库。
func (s *Service) ensureKeys(ctx context.Context) (*Keys, error) {
	if s == nil || s.db == nil {
		return nil, ErrDisabled
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.keys != nil {
		return s.keys, nil
	}
	row, err := dalLoadKeys(s.db.WithContext(ctx))
	if err != nil {
		return nil, err
	}
	if row == nil {
		privateKey, publicKey, genErr := webpush.GenerateVAPIDKeys()
		if genErr != nil {
			return nil, genErr
		}
		encrypted, encErr := provider.EncryptAPIKey(s.cfg.Secret, privateKey)
		if encErr != nil {
			return nil, encErr
		}
		row = &Keys{PublicKey: publicKey, PrivateKey: encrypted, CreatedAt: time.Now()}
		if err := dalSaveKeys(s.db.WithContext(ctx), row); err != nil {
			return nil, err
		}
		s.log.Info("push: 已生成 VAPID 密钥")
	}
	s.keys = row
	return row, nil
}

// privateKey 解出 VAPID 私钥。
func (s *Service) privateKey(ctx context.Context) (*Keys, string, error) {
	keys, err := s.ensureKeys(ctx)
	if err != nil {
		return nil, "", err
	}
	plain, err := provider.DecryptAPIKey(s.cfg.Secret, keys.PrivateKey)
	if err != nil {
		return nil, "", err
	}
	return keys, plain, nil
}

// Subscribe 保存一条订阅。
func (s *Service) Subscribe(ctx context.Context, userID uint, endpoint, p256dh, auth, userAgent string) error {
	if s == nil || s.db == nil {
		return ErrDisabled
	}
	endpoint = strings.TrimSpace(endpoint)
	p256dh = strings.TrimSpace(p256dh)
	auth = strings.TrimSpace(auth)
	if endpoint == "" || p256dh == "" || auth == "" {
		return ErrBadInput
	}
	// 只接受推送服务的 https 端点：别把它变成任意 URL 请求器
	if !strings.HasPrefix(endpoint, "https://") {
		return ErrBadInput
	}
	row := &Subscription{
		UserID:    userID,
		Endpoint:  endpoint,
		P256DH:    p256dh,
		Auth:      auth,
		UserAgent: truncate(userAgent, 250),
	}
	return dalCreateSubscription(s.db.WithContext(ctx), row)
}

// Unsubscribe 删除一条订阅。
func (s *Service) Unsubscribe(ctx context.Context, userID uint, endpoint string) error {
	if s == nil || s.db == nil {
		return ErrDisabled
	}
	if strings.TrimSpace(endpoint) == "" {
		return ErrBadInput
	}
	return dalDeleteSubscription(s.db.WithContext(ctx), userID, strings.TrimSpace(endpoint))
}

// Subscribed 判断该用户是否有至少一条订阅。
func (s *Service) Subscribed(ctx context.Context, userID uint) (bool, error) {
	if s == nil || s.db == nil {
		return false, nil
	}
	rows, err := dalListSubscriptions(s.db.WithContext(ctx), userID)
	if err != nil {
		return false, err
	}
	return len(rows) > 0, nil
}

// Notify 给某个用户的所有设备推一条通知。
//
// 推送失败不返回错误：订阅过期（404/410）就地清理，其它错误只记日志。
// 通知是锦上添花，不能因为它让对话请求失败。
func (s *Service) Notify(ctx context.Context, userID uint, payload Payload) {
	if s == nil || s.db == nil {
		return
	}
	rows, err := dalListSubscriptions(s.db.WithContext(ctx), userID)
	if err != nil || len(rows) == 0 {
		return
	}
	keys, privateKey, err := s.privateKey(ctx)
	if err != nil {
		s.log.Warn("push: 读取 VAPID 密钥失败", "error", err)
		return
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return
	}
	options := &webpush.Options{
		Subscriber:      s.cfg.Subject,
		VAPIDPublicKey:  keys.PublicKey,
		VAPIDPrivateKey: privateKey,
		TTL:             600,
		Urgency:         webpush.UrgencyNormal,
	}
	for i := range rows {
		sub := &webpush.Subscription{
			Endpoint: rows[i].Endpoint,
			Keys: webpush.Keys{
				P256dh: rows[i].P256DH,
				Auth:   rows[i].Auth,
			},
		}
		resp, sendErr := webpush.SendNotificationWithContext(ctx, body, sub, options)
		if sendErr != nil {
			s.log.Warn("push: 发送失败", "error", sendErr)
			continue
		}
		// 404 / 410 表示订阅已失效（用户卸载了 PWA 或清了数据），清掉别一直重试
		if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
			_ = dalDeleteSubscriptionByEndpoint(s.db, rows[i].Endpoint)
		}
		if resp.Body != nil {
			_ = resp.Body.Close()
		}
	}
}

// truncate 按字符截断，避免把超长 User-Agent 塞进库。
func truncate(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}
