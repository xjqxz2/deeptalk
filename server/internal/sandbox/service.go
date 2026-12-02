// Package sandbox 把用户（或模型）提交的代码交给隔离的执行器运行。
//
// 安全边界在执行器那一侧：本包只负责「发请求、限流、截断输出」。
// **绝对不要在应用进程内执行用户代码**——应用进程里有数据库、密钥和全部用户数据。
//
// 与执行器的通信走 Unix socket 而不是 TCP：执行器可以完全不开网络
// （--network none），被执行的代码连不到外网，也连不到同机其它服务。
package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// 业务错误。
var (
	ErrDisabled = errors.New("sandbox is disabled")    // 未配置执行器
	ErrTooLarge = errors.New("code is too large")      // 源码超出上限
	ErrTimeout  = errors.New("execution timed out")    // 执行超时
	ErrUpstream = errors.New("sandbox upstream error") // 执行器异常
)

// 限制。取值偏保守：这台机器只有 2 核 / 1.8G 内存，同机还跑着别的服务。
const (
	MaxSourceBytes   = 16 << 10 // 源码上限 16KB：够写分析脚本，不够塞二进制
	MaxOutputBytes   = 16 << 10 // 输出上限 16KB，超出截断
	MaxTimeoutMS     = 10_000   // 单次执行最长 10 秒
	DefaultTimeoutMS = 5_000    // 默认 5 秒
)

// Options 是构造参数。
type Options struct {
	// SocketPath 是执行器的 Unix socket 路径；空表示不启用
	SocketPath string
	// Timeout 是单次调用的总超时（应大于 MaxTimeoutMS）
	Timeout time.Duration
}

// Service 执行用户代码。
type Service struct {
	socketPath string
	client     *http.Client
}

// NewService 创建执行器客户端。
func NewService(opts Options) *Service {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	socketPath := strings.TrimSpace(opts.SocketPath)
	transport := &http.Transport{}
	if socketPath != "" {
		dialer := &net.Dialer{Timeout: 5 * time.Second}
		transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", socketPath)
		}
	}
	return &Service{
		socketPath: socketPath,
		client:     &http.Client{Timeout: timeout, Transport: transport},
	}
}

// Enabled 表示是否配置了执行器。
func (s *Service) Enabled() bool { return s != nil && s.socketPath != "" }

// Result 是一次执行的结果。
type Result struct {
	Language  string // 语言展示名
	Stdout    string // 标准输出（可能被截断）
	Stderr    string // 标准错误（可能被截断）
	ExitCode  int    // 退出码；124 表示超时
	Duration  int    // 耗时（毫秒）
	Truncated bool   // 输出是否被截断
}

// executeRequest 是执行器的请求体（协议见 deploy/sandbox/server.py）。
type executeRequest struct {
	Language  string `json:"language"`
	Code      string `json:"code"`
	TimeoutMS int    `json:"timeout_ms"`
}

// executeResponse 是执行器的响应体。
type executeResponse struct {
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	ExitCode   int    `json:"exit_code"`
	DurationMS int    `json:"duration_ms"`
	Truncated  bool   `json:"truncated"`
	Error      string `json:"error"`
}

// supported 是执行器内置的语言，必须与 server.py 的 LANGUAGES 一致。
var supported = map[string]bool{"python": true, "bash": true}

// LanguageName 把内部语言名转成展示名。
func LanguageName(language string) string {
	switch language {
	case "python":
		return "Python"
	case "javascript":
		return "JavaScript"
	case "bash":
		return "Bash"
	default:
		return language
	}
}

// Run 执行一段代码。
func (s *Service) Run(ctx context.Context, language, code string, timeoutMS int) (*Result, error) {
	if !s.Enabled() {
		return nil, ErrDisabled
	}
	language = strings.ToLower(strings.TrimSpace(language))
	if !supported[language] {
		return nil, fmt.Errorf("%w: unsupported language %q", ErrUpstream, language)
	}
	if strings.TrimSpace(code) == "" {
		return nil, fmt.Errorf("%w: code is empty", ErrUpstream)
	}
	if len(code) > MaxSourceBytes {
		return nil, ErrTooLarge
	}
	if timeoutMS <= 0 {
		timeoutMS = DefaultTimeoutMS
	}
	if timeoutMS > MaxTimeoutMS {
		timeoutMS = MaxTimeoutMS
	}
	payload, err := json.Marshal(executeRequest{Language: language, Code: code, TimeoutMS: timeoutMS})
	if err != nil {
		return nil, err
	}
	// 走 Unix socket 时主机名无意义，填占位即可
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://sandbox/execute", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, ErrTimeout
		}
		return nil, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	var parsed executeResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUpstream, err)
	}
	if resp.StatusCode != http.StatusOK || parsed.Error != "" {
		reason := parsed.Error
		if reason == "" {
			reason = fmt.Sprintf("status %d", resp.StatusCode)
		}
		return nil, fmt.Errorf("%w: %s", ErrUpstream, reason)
	}
	result := &Result{
		Language:  LanguageName(language),
		Stdout:    parsed.Stdout,
		Stderr:    parsed.Stderr,
		ExitCode:  parsed.ExitCode,
		Duration:  parsed.DurationMS,
		Truncated: parsed.Truncated,
	}
	// 执行器已截断过一次，这里再兜一层，防止响应被改写后超限
	if len(result.Stdout) > MaxOutputBytes {
		result.Stdout = result.Stdout[:MaxOutputBytes]
		result.Truncated = true
	}
	if len(result.Stderr) > MaxOutputBytes {
		result.Stderr = result.Stderr[:MaxOutputBytes]
		result.Truncated = true
	}
	return result, nil
}
