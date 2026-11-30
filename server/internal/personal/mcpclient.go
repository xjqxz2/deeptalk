package personal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// 连接与调用限制。
const (
	// dialTimeout 是建立 MCP 会话的超时。
	dialTimeout = 10 * time.Second
	// callTimeout 是单次工具调用的超时。
	callTimeout = 30 * time.Second
)

// 传输方式。
const (
	TransportHTTP = "http" // Streamable HTTP（MCP 现行标准）
	TransportSSE  = "sse"  // 旧版 HTTP+SSE
)

// NormalizeTransport 归一化传输方式，非法值回退到 http。
func NormalizeTransport(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case TransportSSE:
		return TransportSSE
	default:
		return TransportHTTP
	}
}

// ValidateEndpoint 校验 MCP 端点，避免 SSRF。
// 规则：只允许 http/https；生产只允许 https；拒绝回环、私网、链路本地地址。
func ValidateEndpoint(raw string, requireTLS bool) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" {
		return errors.New("MCP 地址格式不正确")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return errors.New("MCP 地址只支持 http 或 https")
	}
	if requireTLS && scheme != "https" {
		return errors.New("生产环境要求 MCP 地址使用 https")
	}
	host := parsed.Hostname()
	ips, err := net.LookupIP(host)
	if err != nil {
		return errors.New("MCP 域名无法解析")
	}
	for _, ip := range ips {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
			return errors.New("MCP 地址不能指向内网或本机")
		}
	}
	return nil
}

// ToolInfo 是 MCP 工具的定义，直接透传给上游模型。
type ToolInfo struct {
	Name        string          // 工具名
	Description string          // 说明
	InputSchema json.RawMessage // JSON Schema
}

// Connection 是到某个 MCP 服务器的一次会话。
type Connection struct {
	ServerID uint       // 归属记录
	Name     string     // 展示名
	Tools    []ToolInfo // 工具列表
	session  *mcpsdk.ClientSession
}

// Close 关闭会话。
func (c *Connection) Close() {
	if c != nil && c.session != nil {
		_ = c.session.Close()
		c.session = nil
	}
}

// CallTool 调用一个工具并返回文本结果。
func (c *Connection) CallTool(ctx context.Context, name string, args map[string]any) (string, error) {
	if c == nil || c.session == nil {
		return "", errors.New("MCP 会话未建立")
	}
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	result, err := c.session.CallTool(callCtx, &mcpsdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return "", err
	}
	if result.IsError {
		return "", fmt.Errorf("MCP 工具返回错误")
	}
	parts := make([]string, 0, len(result.Content))
	for _, item := range result.Content {
		if text, ok := item.(*mcpsdk.TextContent); ok && text.Text != "" {
			parts = append(parts, text.Text)
		}
	}
	return strings.Join(parts, "\n"), nil
}

// dial 建立一个 MCP 会话并读取工具列表。
func dial(ctx context.Context, server *MCPServer) (*Connection, error) {
	headers, err := decodeHeaders(server.HeadersJSON)
	if err != nil {
		return nil, err
	}
	httpClient := &http.Client{
		Timeout: dialTimeout,
		// 自定义请求头由 transport 的 HTTPClient 统一附加
		Transport: &headerTransport{base: http.DefaultTransport, headers: headers},
	}
	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "deeptalk", Version: "1.0"}, nil)
	var transport mcpsdk.Transport
	if NormalizeTransport(server.Transport) == TransportSSE {
		transport = &mcpsdk.SSEClientTransport{Endpoint: server.URL, HTTPClient: httpClient}
	} else {
		transport = &mcpsdk.StreamableClientTransport{Endpoint: server.URL, HTTPClient: httpClient}
	}
	dialCtx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	session, err := client.Connect(dialCtx, transport, nil)
	if err != nil {
		return nil, err
	}
	conn := &Connection{ServerID: server.ID, Name: server.Name, session: session}
	listCtx, listCancel := context.WithTimeout(ctx, dialTimeout)
	defer listCancel()
	for tool, err := range session.Tools(listCtx, nil) {
		if err != nil {
			conn.Close()
			return nil, err
		}
		schema, _ := json.Marshal(tool.InputSchema)
		conn.Tools = append(conn.Tools, ToolInfo{
			Name:        tool.Name,
			Description: tool.Description,
			InputSchema: schema,
		})
	}
	return conn, nil
}

// headerTransport 把用户配置的请求头附加到每次 HTTP 请求上。
type headerTransport struct {
	base    http.RoundTripper // 原始传输
	headers map[string]string // 自定义请求头
}

// RoundTrip 实现 http.RoundTripper。
func (t *headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	for key, value := range t.headers {
		clone.Header.Set(key, value)
	}
	return t.base.RoundTrip(clone)
}

// 会话池：同一用户的服务器会话复用，避免每轮对话都重新握手。
var (
	poolMu sync.Mutex
	pool   = make(map[uint]*Connection) // key = serverID
)

// acquire 复用或新建会话；失败时返回错误并记录。
func acquire(ctx context.Context, server *MCPServer) (*Connection, error) {
	poolMu.Lock()
	if existing, ok := pool[server.ID]; ok {
		poolMu.Unlock()
		return existing, nil
	}
	poolMu.Unlock()

	conn, err := dial(ctx, server)
	if err != nil {
		return nil, err
	}
	poolMu.Lock()
	pool[server.ID] = conn
	poolMu.Unlock()
	return conn, nil
}

// dropConnection 丢弃某个服务器的会话（配置变更、关闭、删除时调用）。
func dropConnection(serverID uint) {
	poolMu.Lock()
	conn := pool[serverID]
	delete(pool, serverID)
	poolMu.Unlock()
	conn.Close()
}

// decodeHeaders 解析请求头 JSON。
func decodeHeaders(raw string) (map[string]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var out map[string]string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, errors.New("请求头格式不正确")
	}
	return out, nil
}
