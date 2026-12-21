package bootstrap

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"deeptalk/apis"
	"deeptalk/apis/middleware"
	"deeptalk/internal/attachment"
	"deeptalk/internal/audit"
	"deeptalk/internal/billing"
	"deeptalk/internal/chat"
	"deeptalk/internal/compliance"
	"deeptalk/internal/geo"
	"deeptalk/internal/memo"
	"deeptalk/internal/memory"
	"deeptalk/internal/personal"
	"deeptalk/internal/provider"
	"deeptalk/internal/push"
	"deeptalk/internal/schedule"
	"deeptalk/internal/search"
	"deeptalk/internal/setting"
	"deeptalk/internal/speech"
	"deeptalk/internal/store"
	"deeptalk/internal/user"
)

// httpServer 包装标准库 http.Server，便于测试与关闭。
type httpServer struct {
	server *http.Server
}

// startHTTP 组装业务服务、路由并开始监听。
// 监听地址来自 app.addr，默认 0.0.0.0:9821。
func (a *App) startHTTP(ctx context.Context) error {
	cfg := a.Config
	// 业务服务按依赖方向手动注入，不使用全局单例
	settings := setting.NewService(a.DB)
	audits := audit.NewService(a.DB)
	// IP 定位：对话注入与登录城市共用同一个实例（带缓存，避免重复查询）
	geoService := geo.NewService(geo.Options{Fallback: geo.Location{}})
	if !cfg.Geo.Enabled {
		geoService = nil
	}
	users := user.NewService(a.DB, settings, audits, user.Options{
		SessionTTL:    cfg.Auth.SessionTTL(),
		LockThreshold: cfg.Auth.LockThreshold,
		LockMinutes:   cfg.Auth.LockMinutes,
		DefaultQuota:  cfg.Auth.DefaultQuotaTokens,
		Geo:           geoService,
	})
	// 个人 MCP 与 Skill：生产环境要求 https，避免明文传输令牌
	personalService := personal.NewService(a.DB, cfg.App.Env != "dev")
	providers := provider.NewService(a.DB, cfg.Security.Secret, cfg.App.Env == "dev", settings, audits)
	attachments, err := attachment.NewService(a.DB, cfg.Uploads.Dir, int64(cfg.Uploads.MaxMB)<<20)
	if err != nil {
		return err
	}
	engines := make([]search.Engine, 0, len(cfg.WebSearch.Engines))
	for _, item := range cfg.WebSearch.Engines {
		engines = append(engines, search.Engine{Name: item.Name, URL: item.URL, Weight: item.Weight})
	}
	// nil interface 与 nil 指针不同：MCP 未启用时保持接口为 nil，检索服务才走本地引擎
	var mcpCaller search.ToolCaller
	if a.MCP != nil {
		mcpCaller = a.MCP
	}
	searcher := search.New(search.Config{
		Enabled:      cfg.WebSearch.Enabled,
		ObscuraBin:   cfg.WebSearch.ObscuraBin,
		EngineURL:    cfg.WebSearch.EngineURL,
		Engines:      engines,
		MaxResults:   cfg.WebSearch.MaxResults,
		Concurrency:  cfg.WebSearch.Concurrency,
		Timeout:      time.Duration(cfg.WebSearch.TimeoutSec) * time.Second,
		PageTimeout:  time.Duration(cfg.WebSearch.PageTimeoutSec) * time.Second,
		HTTPFallback: cfg.WebSearch.HTTPFallback,
		Stealth:      cfg.WebSearch.Stealth,
		MCP:          mcpCaller,
	})
	if searcher != nil {
		// 后台可以随时切换检索来源：自建（无需配置）或 DeepSeek Search API（需密钥）
		searcher.SetDeepSeekProvider(func(ctx context.Context) (string, string) {
			mode := settings.Get(ctx, setting.KeySearchProvider, search.ProviderSelf)
			if mode != search.ProviderDeepSeek {
				return search.ProviderSelf, ""
			}
			enc := settings.Get(ctx, setting.KeySearchDeepSeekKey, "")
			if enc == "" {
				return search.ProviderSelf, ""
			}
			key, err := provider.DecryptAPIKey(cfg.Security.Secret, enc)
			if err != nil {
				return search.ProviderSelf, ""
			}
			return search.ProviderDeepSeek, key
		})
	}
	// 语音输入（DeepSeek ASR）：密钥存在后台设置里（AES-GCM 密文），每次请求现读现解，
	// 后台保存后立即生效、无需重启；未配置时 service 仍存在，只是 enabled=false。
	speechService := speech.NewService(speech.Config{
		APIKey: func(ctx context.Context) string {
			enc := settings.Get(ctx, setting.KeySpeechDeepSeekKey, "")
			if enc == "" {
				return ""
			}
			key, err := provider.DecryptAPIKey(cfg.Security.Secret, enc)
			if err != nil {
				return ""
			}
			return key
		},
		Logger: a.Log,
		DB:     a.DB,
	})
	// 小程序端内容安全：只对 X-Client=mp-weixin 的请求生效
	checker := compliance.New(compliance.Config{
		Enabled:     cfg.WeChat.Security.Enabled,
		Scene:       cfg.WeChat.Security.Scene,
		FailOpen:    cfg.WeChat.Security.FailOpen,
		RequireBind: cfg.WeChat.Security.RequireBind,
	}, a.WeChat, users, a.Log)

	// Web Push：VAPID 私钥用 DEEPTALK_SECRET 加密存库，换了密钥所有已订阅设备都会失效。
	// subject 用站点地址，推送服务出问题时靠它联系运维。
	if a.Presence == nil {
		a.Presence = push.NewPresence()
	}
	if a.Push == nil {
		a.Push = push.NewService(a.DB, push.Config{
			Secret:  cfg.Security.Secret,
			Subject: "https://" + strings.TrimPrefix(strings.TrimPrefix(cfg.App.BaseURL, "https://"), "http://"),
		}, a.Log)
	}

	memoryService := memory.NewService(a.DB)
	a.Memory = memoryService

	billingService := billing.NewService(a.DB)
	memos := memo.NewService(a.DB)
	userStore := store.NewService(a.DB, cfg.Security.Secret)
	chats := chat.NewService(a.DB, providers, users, searcher, attachments, settings, chat.Config{
		// 定时任务需要 chat 才能执行，这里先留空，构造完后再回填
		ToolClient:      a.SSHMCP,
		Apps:            a.DeepApps,
		Memos:           memos,
		Personal:        personalService,
		Store:           userStore,
		Memory:          memoryService,
		ReasoningEffort: cfg.Upstream.ReasoningEffort,
		CompactRatio:    cfg.Context.CompactRatio,
		KeepRatio:       cfg.Context.KeepRatio,
		CacheIdleHours:  cfg.Context.CacheIdleHours,
		IdleMinTokens:   cfg.Context.IdleMinTokens,
		Geo:             geoService,
		Location:        cfg.App.Location,
		Timezone:        cfg.App.Timezone,
		Compliance:      checker,
		Billing:         billingService,
	})
	// 定时任务：runner 就是 chats（执行一轮 / 判定条件）
	scheduleService := schedule.NewService(a.DB, chats)
	bridge := schedule.NewChatBridge(scheduleService, users)
	chats.SetScheduleStore(bridge)
	scheduleService.Start(ctx)
	// 长期记忆的异步整理：独立 goroutine，按 dirty 标记 + 冷却时间限流
	go chats.MemoryLoop(ctx)

	chats.StartCompactionWorker(ctx)

	router := apis.NewRouter(apis.Config{
		Env:    cfg.App.Env,
		DBPath: cfg.Database.DSN,
		Auth: middleware.Config{
			CookieName:     cfg.Auth.CookieName,
			CookieSecure:   cfg.Auth.CookieSecure,
			SessionTTL:     cfg.Auth.SessionTTL(),
			AllowedOrigins: cfg.CORS.AllowedOrigins,
		},
		AllowedOrigins:   cfg.CORS.AllowedOrigins,
		SignMode:         cfg.Security.SignMode,
		SecuritySecret:   cfg.Security.Secret,
		WebSearchEnabled: cfg.WebSearch.Enabled,
	}, apis.Deps{
		Users:       users,
		Providers:   providers,
		Chats:       chats,
		Attachments: attachments,
		Settings:    settings,
		Audits:      audits,
		WeChat:      a.WeChat,
		Billing:     billingService,
		Memos:       memos,
		Personal:    personalService,
		Schedules:   scheduleService,
		Push:        a.Push,
		Presence:    a.Presence,
		Memory:      memoryService,
		Store:       userStore,
		Apps:        a.DeepApps,
		Speech:      speechService,
	}, a.Log)

	listener, err := net.Listen("tcp", cfg.App.Addr)
	if err != nil {
		return err
	}
	server := &http.Server{
		Handler: router,
		// SSE 长连接不能设置 WriteTimeout，否则生成中会被强制断开
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	a.server = &httpServer{server: server}
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			a.Log.Error("http server stopped unexpectedly", "error", err)
		}
	}()
	a.Log.Info("http listening", "addr", listener.Addr().String(), "base_url", cfg.App.BaseURL)
	return nil
}

// stopHTTP 优雅关闭 HTTP 服务；超时后强制关闭，避免 SSE 阻塞退出。
func (a *App) stopHTTP(ctx context.Context) error {
	if a.server == nil {
		return nil
	}
	if err := a.server.server.Shutdown(ctx); err != nil {
		_ = a.server.server.Close()
		return err
	}
	return nil
}
