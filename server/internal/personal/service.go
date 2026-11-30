package personal

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"path"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"deeptalk/internal/user"

	"gorm.io/gorm"
)

// 业务错误。
var (
	ErrNotFound      = errors.New("record not found")    // 记录不存在或不属于当前用户
	ErrDuplicate     = errors.New("name already exists") // 同一用户内重名
	ErrQuotaExceeded = errors.New("quota exceeded")      // 超出套餐配额
	ErrInvalidInput  = errors.New("invalid input")       // 参数不合法
)

// 配额常量：免费版有上限，其余套餐不限。
const (
	FreeMCPLimit   = 5  // 免费版 MCP 上限
	FreeSkillLimit = 10 // 免费版 Skill 上限
	Unlimited      = -1 // 不限
)

// 上传限制。
const (
	maxSkillZipBytes = 2 << 20 // 单个 zip 上限 2MB
	maxSkillFiles    = 200     // zip 内文件数上限
	maxSkillContent  = 20000   // 注入提示词的正文上限（字符）
)

// Service 提供个人 MCP 与 Skill 的管理与连接能力。
type Service struct {
	db         *gorm.DB
	requireTLS bool // 生产环境要求 https
}

// NewService 创建服务；requireTLS 为真时 MCP 端点必须 https。
func NewService(db *gorm.DB, requireTLS bool) *Service {
	return &Service{db: db, requireTLS: requireTLS}
}

// Quota 是某个用户的配额快照。
type Quota struct {
	MCPUsed    int64  `json:"mcp_used"`    // 已用 MCP 数
	MCPLimit   int    `json:"mcp_limit"`   // MCP 上限，-1 表示不限
	SkillUsed  int64  `json:"skill_used"`  // 已用 Skill 数
	SkillLimit int    `json:"skill_limit"` // Skill 上限，-1 表示不限
	Plan       string `json:"plan"`        // 当前套餐
}

// QuotaOf 计算用户当前配额。
// 免费版有上限（5 / 10），专业版及其它套餐不限。
func (s *Service) QuotaOf(ctx context.Context, u *user.User) (Quota, error) {
	mcpUsed, err := dalCountMCPServers(ctx, s.db, u.ID)
	if err != nil {
		return Quota{}, err
	}
	skillUsed, err := dalCountSkills(ctx, s.db, u.ID)
	if err != nil {
		return Quota{}, err
	}
	quota := Quota{
		MCPUsed:    mcpUsed,
		SkillUsed:  skillUsed,
		MCPLimit:   Unlimited,
		SkillLimit: Unlimited,
		Plan:       u.Plan,
	}
	if u.Plan == user.PlanFree {
		quota.MCPLimit = FreeMCPLimit
		quota.SkillLimit = FreeSkillLimit
	}
	return quota, nil
}

// ---------- MCP 服务器 ----------

// MCPServerInput 是新建 / 修改 MCP 服务器的入参。
type MCPServerInput struct {
	Name      string            // 展示名
	URL       string            // 端点
	Transport string            // 传输方式
	Headers   map[string]string // 自定义请求头
	Enabled   *bool             // 开关；nil 表示新建时默认开启
}

// ListMCPServers 返回当前用户的 MCP 服务器列表。
func (s *Service) ListMCPServers(ctx context.Context, userID uint) ([]MCPServer, error) {
	return dalListMCPServers(ctx, s.db, userID)
}

// CreateMCPServer 新建 MCP 服务器并做配额与地址校验。
func (s *Service) CreateMCPServer(ctx context.Context, u *user.User, in MCPServerInput) (*MCPServer, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > 64 {
		return nil, ErrInvalidInput
	}
	endpoint := strings.TrimSpace(in.URL)
	if err := ValidateEndpoint(endpoint, s.requireTLS); err != nil {
		return nil, err
	}
	quota, err := s.QuotaOf(ctx, u)
	if err != nil {
		return nil, err
	}
	if quota.MCPLimit >= 0 && quota.MCPUsed >= int64(quota.MCPLimit) {
		return nil, ErrQuotaExceeded
	}
	if _, err := dalFindMCPServerByName(ctx, s.db, u.ID, name); err == nil {
		return nil, ErrDuplicate
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	headers, err := encodeHeaders(in.Headers)
	if err != nil {
		return nil, err
	}
	item := &MCPServer{
		UserID:      u.ID,
		Name:        name,
		Transport:   NormalizeTransport(in.Transport),
		URL:         endpoint,
		HeadersJSON: headers,
		Enabled:     in.Enabled == nil || *in.Enabled,
	}
	if err := dalCreateMCPServer(ctx, s.db, item); err != nil {
		return nil, err
	}
	return item, nil
}

// UpdateMCPServer 修改 MCP 服务器；只更新传入的字段。
func (s *Service) UpdateMCPServer(ctx context.Context, userID, id uint, in MCPServerInput) (*MCPServer, error) {
	item, err := dalFindMCPServer(ctx, s.db, userID, id)
	if err != nil {
		return nil, ErrNotFound
	}
	update := MCPServerUpdate{Enabled: in.Enabled}
	if name := strings.TrimSpace(in.Name); name != "" && name != item.Name {
		if utf8.RuneCountInString(name) > 64 {
			return nil, ErrInvalidInput
		}
		if _, err := dalFindMCPServerByName(ctx, s.db, userID, name); err == nil {
			return nil, ErrDuplicate
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		update.Name = &name
	}
	if endpoint := strings.TrimSpace(in.URL); endpoint != "" && endpoint != item.URL {
		if err := ValidateEndpoint(endpoint, s.requireTLS); err != nil {
			return nil, err
		}
		update.URL = &endpoint
	}
	if transport := strings.TrimSpace(in.Transport); transport != "" {
		normalized := NormalizeTransport(transport)
		update.Transport = &normalized
	}
	if in.Headers != nil {
		headers, err := encodeHeaders(in.Headers)
		if err != nil {
			return nil, err
		}
		update.Headers = &headers
	}
	if err := dalUpdateMCPServer(ctx, s.db, id, update); err != nil {
		return nil, err
	}
	// 端点或请求头变化后，旧会话必须丢弃，否则仍连着旧配置
	if update.URL != nil || update.Headers != nil || update.Transport != nil {
		dropConnection(id)
	}
	return dalFindMCPServer(ctx, s.db, userID, id)
}

// DeleteMCPServer 物理删除，并释放其会话。
func (s *Service) DeleteMCPServer(ctx context.Context, userID, id uint) error {
	affected, err := dalDeleteMCPServer(ctx, s.db, userID, id)
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	dropConnection(id)
	return nil
}

// ProbeMCPServer 立即连接一次，返回工具名列表并记录结果。
func (s *Service) ProbeMCPServer(ctx context.Context, userID, id uint) ([]string, error) {
	item, err := dalFindMCPServer(ctx, s.db, userID, id)
	if err != nil {
		return nil, ErrNotFound
	}
	dropConnection(id) // 探测总是重新连接，确保拿到最新工具
	conn, dialErr := acquire(ctx, item)
	now := time.Now()
	if dialErr != nil {
		_ = dalRecordMCPProbe(ctx, s.db, id, 0, truncateRunes(dialErr.Error(), 250), now)
		return nil, dialErr
	}
	names := make([]string, 0, len(conn.Tools))
	for _, tool := range conn.Tools {
		names = append(names, tool.Name)
	}
	sort.Strings(names)
	_ = dalRecordMCPProbe(ctx, s.db, id, len(conn.Tools), "", now)
	return names, nil
}

// UserTools 汇总某用户启用的 MCP 工具，供对话下发。
// 单个服务器连接失败只记录错误，不影响其它工具。
func (s *Service) UserTools(ctx context.Context, userID uint) []ToolInfo {
	servers, err := dalListEnabledMCPServers(ctx, s.db, userID)
	if err != nil {
		return nil
	}
	out := make([]ToolInfo, 0, 16)
	seen := make(map[string]struct{}, 16)
	for i := range servers {
		server := &servers[i]
		conn, dialErr := acquire(ctx, server)
		if dialErr != nil {
			_ = dalRecordMCPProbe(ctx, s.db, server.ID, 0, truncateRunes(dialErr.Error(), 250), time.Now())
			continue
		}
		for _, tool := range conn.Tools {
			if _, ok := seen[tool.Name]; ok {
				continue // 工具名冲突时保留先出现的
			}
			seen[tool.Name] = struct{}{}
			out = append(out, tool)
		}
	}
	return out
}

// CallTool 调用某用户某个工具；只在自己启用的服务器里找。
func (s *Service) CallTool(ctx context.Context, userID uint, name string, args map[string]any) (string, error) {
	servers, err := dalListEnabledMCPServers(ctx, s.db, userID)
	if err != nil {
		return "", err
	}
	for i := range servers {
		server := &servers[i]
		conn, dialErr := acquire(ctx, server)
		if dialErr != nil {
			continue
		}
		for _, tool := range conn.Tools {
			if tool.Name != name {
				continue
			}
			return conn.CallTool(ctx, name, args)
		}
	}
	return "", errors.New("工具不存在")
}

// ---------- Skill ----------

// ListSkills 返回当前用户的 Skill 列表（正文不下发）。
func (s *Service) ListSkills(ctx context.Context, userID uint) ([]Skill, error) {
	return dalListSkills(ctx, s.db, userID)
}

// CreateSkill 解析上传的 zip 并保存。
func (s *Service) CreateSkill(ctx context.Context, u *user.User, fileName string, data []byte) (*Skill, error) {
	if len(data) == 0 || len(data) > maxSkillZipBytes {
		return nil, ErrInvalidInput
	}
	quota, err := s.QuotaOf(ctx, u)
	if err != nil {
		return nil, err
	}
	if quota.SkillLimit >= 0 && quota.SkillUsed >= int64(quota.SkillLimit) {
		return nil, ErrQuotaExceeded
	}
	parsed, err := parseSkillZip(data)
	if err != nil {
		return nil, err
	}
	name := parsed.name
	if name == "" {
		name = strings.TrimSuffix(path.Base(strings.ReplaceAll(fileName, "\\", "/")), ".zip")
	}
	if utf8.RuneCountInString(name) > 64 {
		name = truncateRunes(name, 64)
	}
	item := &Skill{
		UserID:      u.ID,
		Name:        name,
		Description: parsed.description,
		Content:     parsed.content,
		FileCount:   parsed.fileCount,
		SizeBytes:   int64(len(data)),
		Enabled:     true,
	}
	if err := dalCreateSkill(ctx, s.db, item); err != nil {
		return nil, err
	}
	return item, nil
}

// UpdateSkill 修改名称或开关。
func (s *Service) UpdateSkill(ctx context.Context, userID, id uint, name *string, enabled *bool) (*Skill, error) {
	if _, err := dalFindSkill(ctx, s.db, userID, id); err != nil {
		return nil, ErrNotFound
	}
	update := SkillUpdate{Enabled: enabled}
	if name != nil {
		trimmed := strings.TrimSpace(*name)
		if trimmed == "" || utf8.RuneCountInString(trimmed) > 64 {
			return nil, ErrInvalidInput
		}
		update.Name = &trimmed
	}
	if err := dalUpdateSkill(ctx, s.db, id, update); err != nil {
		return nil, err
	}
	return dalFindSkill(ctx, s.db, userID, id)
}

// DeleteSkill 物理删除。
func (s *Service) DeleteSkill(ctx context.Context, userID, id uint) error {
	affected, err := dalDeleteSkill(ctx, s.db, userID, id)
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// UserSkills 返回启用的 Skill 正文，供注入系统提示。
func (s *Service) UserSkills(ctx context.Context, userID uint) []Skill {
	items, err := dalListEnabledSkills(ctx, s.db, userID)
	if err != nil {
		return nil
	}
	return items
}

// parsedSkill 是 zip 解析结果。
type parsedSkill struct {
	name        string // 名称
	description string // 描述
	content     string // 指令正文
	fileCount   int    // 文件数
}

// parseSkillZip 解压并提取 SKILL.md；没有 markdown 时返回错误。
// 只读取文本文件内容，不做落盘，避免路径穿越与磁盘占用。
func parseSkillZip(data []byte) (parsedSkill, error) {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return parsedSkill{}, errors.New("不是有效的 zip 文件")
	}
	if len(reader.File) > maxSkillFiles {
		return parsedSkill{}, errors.New("zip 内文件过多")
	}
	var (
		bestName  string
		bestScore = -1
		content   string
		parsed    = parsedSkill{fileCount: len(reader.File)}
	)
	for _, file := range reader.File {
		if file.FileInfo().IsDir() {
			continue
		}
		cleaned := path.Clean(strings.ReplaceAll(file.Name, "\\", "/"))
		if strings.HasPrefix(cleaned, "../") || path.IsAbs(cleaned) {
			continue // 拒绝路径穿越
		}
		if !strings.HasSuffix(strings.ToLower(cleaned), ".md") {
			continue
		}
		// SKILL.md 优先级最高，其余 markdown 作为备选
		score := 0
		if strings.EqualFold(path.Base(cleaned), "SKILL.md") {
			score = 2
		} else if score > bestScore {
			score = 1
		}
		if score <= bestScore {
			continue
		}
		opened, openErr := file.Open()
		if openErr != nil {
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(opened, maxSkillContent*4))
		opened.Close()
		if readErr != nil {
			continue
		}
		bestScore = score
		bestName = cleaned
		content = string(raw)
		if score == 2 {
			break
		}
	}
	if strings.TrimSpace(content) == "" {
		return parsedSkill{}, errors.New("zip 里没有找到 SKILL.md 或 markdown 说明")
	}
	parsed.name = skillNameFromPath(bestName)
	parsed.description, content = splitFrontMatter(content)
	if utf8.RuneCountInString(content) > maxSkillContent {
		content = truncateRunes(content, maxSkillContent)
	}
	parsed.content = strings.TrimSpace(content)
	if parsed.description == "" {
		parsed.description = firstParagraph(parsed.content)
	}
	if utf8.RuneCountInString(parsed.description) > 250 {
		parsed.description = truncateRunes(parsed.description, 250)
	}
	return parsed, nil
}

// skillNameFromPath 从 zip 内路径推断名称：优先用所在目录名，其次文件名。
func skillNameFromPath(p string) string {
	dir := path.Dir(p)
	if dir != "." && dir != "/" {
		return path.Base(dir)
	}
	return strings.TrimSuffix(path.Base(p), path.Ext(p))
}

// splitFrontMatter 解析 markdown 头部的 YAML front matter，返回 description 与正文。
func splitFrontMatter(content string) (string, string) {
	trimmed := strings.TrimPrefix(content, "\ufeff")
	if !strings.HasPrefix(trimmed, "---") {
		return "", trimmed
	}
	rest := strings.TrimPrefix(trimmed, "---")
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return "", trimmed
	}
	header := rest[:end]
	body := rest[end+len("\n---"):]
	description := ""
	for _, line := range strings.Split(header, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(key), "description") {
			description = strings.Trim(strings.TrimSpace(value), `"'`)
			if utf8.RuneCountInString(description) > 250 {
				description = truncateRunes(description, 250)
			}
		}
	}
	return description, body
}

// firstParagraph 取正文第一段作为描述。
func firstParagraph(content string) string {
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		return trimmed
	}
	return ""
}

// encodeHeaders 序列化请求头。
func encodeHeaders(headers map[string]string) (string, error) {
	if len(headers) == 0 {
		return "", nil
	}
	cleaned := make(map[string]string, len(headers))
	for key, value := range headers {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		if utf8.RuneCountInString(value) > 512 {
			return "", ErrInvalidInput
		}
		cleaned[key] = value
	}
	if len(cleaned) == 0 {
		return "", nil
	}
	raw, err := jsonMarshal(cleaned)
	if err != nil {
		return "", ErrInvalidInput
	}
	return raw, nil
}

// truncateRunes 按字符截断。
func truncateRunes(text string, max int) string {
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	return string(runes[:max])
}
