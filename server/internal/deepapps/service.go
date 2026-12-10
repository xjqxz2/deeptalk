// Package deepapps 是 deepapps 容器管理器的 MCP 客户端。
//
// 它只负责「按用户维护 MCP 会话」这件事：deepapps 在握手时用
// X-Deepapps-Owner 绑定归属用户，所以不同用户必须是不同会话，
// 不能像 Obscura 那样全进程共用一个。
//
// MCP 协议本身（握手、JSON-RPC、工具列举）全部由 internal/mcp 里的
// 官方 go-sdk 完成，本包不实现任何协议细节。
package deepapps

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"deeptalk/internal/mcp"

	"gorm.io/gorm"
)

// 默认参数。
const (
	// DefaultTimeout 覆盖一次工具调用；app_deploy 要等构建与健康检查，故放宽到 5 分钟。
	DefaultTimeout = 5 * time.Minute
	// DefaultIdleTTL 是会话空闲多久后回收，避免长期占用 deepapps 侧的会话。
	DefaultIdleTTL = 30 * time.Minute
	// errorCooldown 是连接失败后的静默期，避免每个请求都白等一次握手超时。
	errorCooldown = 60 * time.Second
	// sweepInterval 是空闲会话扫描间隔。
	sweepInterval = time.Minute
	// probeTimeout 是健康检查超时。
	probeTimeout = 5 * time.Second
)

// Session 是一个已建立的 MCP 会话，*mcp.Client 直接满足该接口。
type Session interface {
	Tools() []mcp.ToolInfo
	CallTool(ctx context.Context, name string, args any) (string, error)
	Close() error
}

// SetAliasDB 注入别名表所在的数据库。
// 允许为 nil：那样只是不能改名，列表与部署照常工作。
func (s *Service) SetAliasDB(db *gorm.DB) {
	if s == nil {
		return
	}
	s.db = db
}

// Config 描述 deepapps 的接入参数。
type Config struct {
	Endpoint string        // MCP 端点，例如 http://host.docker.internal:9824/mcp
	Key      string        // X-Deepapps-Key
	Timeout  time.Duration // 单次工具调用超时
	IdleTTL  time.Duration // 会话空闲回收时间
}

// Service 管理每个用户一条 MCP 会话，并缓存工具目录。
// 工具目录对所有用户相同，因此只在首次握手成功后缓存一次。
type Service struct {
	cfg  Config
	log  *slog.Logger
	dial func(ctx context.Context, owner string) (Session, error)
	now  func() time.Time

	probe *http.Client

	// db 只用于应用显示名（别名表）；为 nil 时改名能力关闭，其余功能不受影响。
	db *gorm.DB

	mu        sync.Mutex
	sessions  map[uint]*entry
	tools     []mcp.ToolInfo
	lastSweep time.Time
	lastErr   string
	lastErrAt time.Time
}

// entry 是一条用户会话及其最后使用时间。
type entry struct {
	sess     Session
	lastUsed time.Time
}

// NewService 创建客户端；cfg.Endpoint 为空时返回 nil，表示未启用。
func NewService(cfg Config, logger *slog.Logger) *Service {
	if strings.TrimSpace(cfg.Endpoint) == "" {
		return nil
	}
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultTimeout
	}
	if cfg.IdleTTL <= 0 {
		cfg.IdleTTL = DefaultIdleTTL
	}
	s := &Service{
		cfg:      cfg,
		log:      logger,
		sessions: make(map[uint]*entry),
		now:      time.Now,
		probe:    &http.Client{Timeout: probeTimeout},
	}
	s.dial = s.newSession
	return s
}

// Endpoint 返回配置的端点，用于启动日志。
func (s *Service) Endpoint() string {
	if s == nil {
		return ""
	}
	return s.cfg.Endpoint
}

// Probe 探活，只在启动时调用一次，决定是否把应用工具下发给模型。
func (s *Service) Probe(ctx context.Context) error {
	if s == nil {
		return errors.New("deepapps 未启用")
	}
	endpoint := strings.TrimSuffix(s.cfg.Endpoint, "/") + "/healthz"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	if s.cfg.Key != "" {
		req.Header.Set("X-Deepapps-Key", s.cfg.Key)
	}
	resp, err := s.probe.Do(req)
	if err != nil {
		return fmt.Errorf("deepapps healthz: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("deepapps healthz: http %d", resp.StatusCode)
	}
	return nil
}

// Tools 返回缓存的工具目录；没有缓存时用当前用户建立一次会话获取。
// 握手失败但已有缓存时仍返回缓存，避免一次抖动就让模型看不到应用工具。
func (s *Service) Tools(ctx context.Context, userID uint) []mcp.ToolInfo {
	if s == nil {
		return nil
	}
	if cached := s.cachedTools(); cached != nil {
		return cached
	}
	if s.coolingDown() {
		return nil
	}
	if _, err := s.session(ctx, userID); err != nil {
		s.noteError(err)
		return nil
	}
	return s.cachedTools()
}

// CallTool 在归属用户的会话上调用一个工具。
// 会话可能因为 deepapps 重启而失效，这里丢弃后重连重试一次。
func (s *Service) CallTool(ctx context.Context, userID uint, name string, args any) (string, error) {
	if s == nil {
		return "", errors.New("deepapps 未启用")
	}
	sess, err := s.session(ctx, userID)
	if err != nil {
		s.noteError(err)
		return "", err
	}
	out, callErr := sess.CallTool(ctx, name, args)
	if callErr == nil {
		return out, nil
	}
	// 只重试一次：真正的业务错误（配额、状态不允许）重试也没用，
	// 但会话失效是常见情况，重连后通常就好了。
	s.drop(userID, sess)
	retry, err := s.session(ctx, userID)
	if err != nil {
		s.noteError(err)
		return "", callErr
	}
	return retry.CallTool(ctx, name, args)
}

// Close 关闭全部会话。
func (s *Service) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	entries := s.sessions
	s.sessions = make(map[uint]*entry)
	s.mu.Unlock()
	for _, item := range entries {
		_ = item.sess.Close()
	}
}

// session 返回该用户的会话，没有就建立一条。
func (s *Service) session(ctx context.Context, userID uint) (Session, error) {
	s.mu.Lock()
	s.sweepLocked()
	if item, ok := s.sessions[userID]; ok {
		item.lastUsed = s.now()
		sess := item.sess
		s.mu.Unlock()
		return sess, nil
	}
	s.mu.Unlock()

	// 握手不能持锁：一次连接要上百毫秒，会把其他用户的工具调用堵住。
	sess, err := s.dial(ctx, strconv.FormatUint(uint64(userID), 10))
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if item, ok := s.sessions[userID]; ok {
		// 并发下别人先连上了，丢弃自己这条，复用已有的
		_ = sess.Close()
		item.lastUsed = s.now()
		return item.sess, nil
	}
	s.sessions[userID] = &entry{sess: sess, lastUsed: s.now()}
	s.cacheToolsLocked(sess)
	return sess, nil
}

// drop 丢弃一条会话（仅当它仍是当前会话时才关闭，避免误关并发新建的会话）。
func (s *Service) drop(userID uint, sess Session) {
	s.mu.Lock()
	item, ok := s.sessions[userID]
	if ok && item.sess == sess {
		delete(s.sessions, userID)
	}
	s.mu.Unlock()
	if ok && item.sess == sess {
		_ = sess.Close()
	}
}

// sweepLocked 回收空闲会话；按固定间隔执行，避免每次调用都遍历。
func (s *Service) sweepLocked() {
	now := s.now()
	if now.Sub(s.lastSweep) < sweepInterval {
		return
	}
	s.lastSweep = now
	var expired []Session
	for userID, item := range s.sessions {
		if now.Sub(item.lastUsed) >= s.cfg.IdleTTL {
			delete(s.sessions, userID)
			expired = append(expired, item.sess)
		}
	}
	if len(expired) == 0 {
		return
	}
	// 关闭会话不持锁执行，避免 deepapps 侧慢响应拖住整个池。
	go func() {
		for _, sess := range expired {
			_ = sess.Close()
		}
	}()
}

// cacheToolsLocked 记录工具目录，只缓存一次。
func (s *Service) cacheToolsLocked(sess Session) {
	if len(s.tools) > 0 {
		return
	}
	defs := sess.Tools()
	if len(defs) == 0 {
		return
	}
	s.tools = append([]mcp.ToolInfo(nil), defs...)
	s.lastErr = ""
	s.lastErrAt = time.Time{}
	s.log.Info("deepapps tools ready", "count", len(defs), "endpoint", s.cfg.Endpoint)
}

// cachedTools 返回工具目录副本。
func (s *Service) cachedTools() []mcp.ToolInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.tools) == 0 {
		return nil
	}
	return append([]mcp.ToolInfo(nil), s.tools...)
}

// coolingDown 判断是否处于连接失败静默期。
func (s *Service) coolingDown() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.lastErrAt.IsZero() && s.now().Sub(s.lastErrAt) < errorCooldown
}

// noteError 记录最近一次连接失败，并抑制重复日志。
func (s *Service) noteError(err error) {
	if err == nil {
		return
	}
	message := err.Error()
	s.mu.Lock()
	changed := message != s.lastErr || s.lastErrAt.IsZero() || s.now().Sub(s.lastErrAt) >= errorCooldown
	s.lastErr = message
	s.lastErrAt = s.now()
	s.mu.Unlock()
	if changed {
		s.log.Warn("deepapps unavailable", "error", err, "endpoint", s.cfg.Endpoint)
	}
}

// newSession 用指定归属用户建立 MCP 会话。
func (s *Service) newSession(ctx context.Context, owner string) (Session, error) {
	headers := make(map[string]string, 2)
	if s.cfg.Key != "" {
		headers["X-Deepapps-Key"] = s.cfg.Key
	}
	if owner != "" {
		headers["X-Deepapps-Owner"] = owner
	}
	return mcp.Start(ctx, mcp.Config{
		Endpoint: s.cfg.Endpoint,
		Headers:  headers,
		Timeout:  s.cfg.Timeout,
		// 握手要快：deepapps 挂掉时不能让用户的首条消息等 10 秒
		ConnectTimeout: 5 * time.Second,
	}, s.log)
}

// ListApps 取当前用户的应用列表，并把显示名换成用户改过的名字。
//
// 别名只影响这里返回的 Name，AppID 与容器状态仍然以 deepapps 为准。
func (s *Service) ListApps(ctx context.Context, userID uint) ([]AppSummary, error) {
	out, err := s.CallTool(ctx, userID, "app_list", map[string]any{})
	if err != nil {
		return nil, err
	}
	items, parseErr := ParseAppList(out)
	if parseErr != nil {
		return nil, parseErr
	}
	aliases := map[string]string{}
	if s.db != nil {
		if loaded, aliasErr := dalListAliases(s.db, userID); aliasErr == nil {
			aliases = loaded
		}
	}
	for i := range items {
		if name, ok := aliases[items[i].AppID]; ok && name != "" {
			items[i].Name = name
		}
	}
	return items, nil
}

// RenameApp 设置应用在小橘里的显示名；name 为空表示恢复原名。
//
// 注意：deepapps 没有改名能力，这里改的是小橘侧的别名，
// 只影响面板与列表里显示的名字，不影响应用本身。
func (s *Service) RenameApp(ctx context.Context, userID uint, appID, name string) error {
	if s.db == nil {
		return errors.New("显示名功能未启用")
	}
	appID = strings.TrimSpace(appID)
	if appID == "" {
		return errors.New("缺少应用 ID")
	}
	// 必须确认这个应用确实属于该用户：别名表是按 owner 存的，
	// 不校验的话任何人都能给别人的应用起名字。
	if _, err := s.CallTool(ctx, userID, "app_get", map[string]any{"app_id": appID}); err != nil {
		return err
	}
	return dalUpsertAlias(s.db, userID, appID, strings.TrimSpace(name))
}

// DeleteApp 删除应用（容器 + 数据卷 + 镜像 + 源码），不可恢复。
func (s *Service) DeleteApp(ctx context.Context, userID uint, appID string) error {
	appID = strings.TrimSpace(appID)
	if appID == "" {
		return errors.New("缺少应用 ID")
	}
	if _, err := s.CallTool(ctx, userID, "app_delete", map[string]any{
		"app_id":  appID,
		"confirm": true,
	}); err != nil {
		return err
	}
	// 应用没了，别名一起清掉，避免以后重建同名应用时串到旧名字
	if s.db != nil {
		_ = dalUpsertAlias(s.db, userID, appID, "")
	}
	return nil
}

// StopApp 停止应用（可再启动）。
func (s *Service) StopApp(ctx context.Context, userID uint, appID string) error {
	if strings.TrimSpace(appID) == "" {
		return errors.New("缺少应用 ID")
	}
	_, err := s.CallTool(ctx, userID, "app_stop", map[string]any{"app_id": appID})
	return err
}

// StartApp 启动应用。
func (s *Service) StartApp(ctx context.Context, userID uint, appID string) error {
	if strings.TrimSpace(appID) == "" {
		return errors.New("缺少应用 ID")
	}
	_, err := s.CallTool(ctx, userID, "app_start", map[string]any{"app_id": appID})
	return err
}
