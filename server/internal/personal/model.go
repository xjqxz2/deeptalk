// Package personal 管理用户自己的 MCP 服务器与 Skill：
// 数据按 user_id 隔离，只有本人可见可用；开关关闭即不参与对话。
package personal

import (
	"context"
	"time"

	"gorm.io/gorm"
)

// MCPServer 是用户自定义的 MCP 服务器（HTTP 传输）。
// 出于安全考虑不提供 stdio：那等于在服务进程里执行用户提交的命令。
type MCPServer struct {
	ID            uint       `gorm:"primaryKey" json:"id"`                             // 主键
	UserID        uint       `gorm:"index;not null" json:"-"`                          // 归属用户，不外发
	Name          string     `gorm:"size:64;not null" json:"name"`                     // 展示名，同一用户内唯一
	Transport     string     `gorm:"size:16;not null;default:'http'" json:"transport"` // http（Streamable HTTP）/ sse
	URL           string     `gorm:"size:512;not null" json:"url"`                     // 服务端点
	HeadersJSON   string     `gorm:"type:text;not null;default:''" json:"-"`           // 自定义请求头（JSON），不直接下发
	Enabled       bool       `gorm:"not null" json:"enabled"`                          // 开关：关则不参与对话
	ToolCount     int        `gorm:"not null;default:0" json:"tool_count"`             // 最近探测到的工具数
	LastError     string     `gorm:"size:255;not null;default:''" json:"last_error"`   // 最近一次连接错误
	LastCheckedAt *time.Time `gorm:"index" json:"last_checked_at"`                     // 最近探测时间
	CreatedAt     time.Time  `gorm:"index" json:"created_at"`                          // 创建时间
	UpdatedAt     time.Time  `json:"updated_at"`                                       // 更新时间
}

// Skill 是用户上传的 .zip 技能包，正文会按需注入系统提示。
type Skill struct {
	ID          uint      `gorm:"primaryKey" json:"id"`                            // 主键
	UserID      uint      `gorm:"index;not null" json:"-"`                         // 归属用户
	Name        string    `gorm:"size:64;not null" json:"name"`                    // 名称
	Description string    `gorm:"size:255;not null;default:''" json:"description"` // 描述
	Content     string    `gorm:"type:text;not null" json:"-"`                     // 指令正文，列表接口不下发
	FileCount   int       `gorm:"not null;default:0" json:"file_count"`            // zip 内文件数
	SizeBytes   int64     `gorm:"not null;default:0" json:"size_bytes"`            // 原始 zip 大小
	Enabled     bool      `gorm:"not null" json:"enabled"`                         // 开关
	CreatedAt   time.Time `gorm:"index" json:"created_at"`                         // 创建时间
	UpdatedAt   time.Time `json:"updated_at"`                                      // 更新时间
}

// Migrate 建表。
func Migrate(db *gorm.DB) error {
	return db.AutoMigrate(&MCPServer{}, &Skill{})
}

// ---------- MCP 服务器数据访问 ----------

// dalListMCPServers 返回某用户的全部 MCP 服务器。
func dalListMCPServers(ctx context.Context, db *gorm.DB, userID uint) ([]MCPServer, error) {
	var items []MCPServer
	err := db.WithContext(ctx).Where("user_id = ?", userID).
		Order("created_at DESC, id DESC").Find(&items).Error
	return items, err
}

// dalListEnabledMCPServers 返回某用户启用的 MCP 服务器，供对话使用。
func dalListEnabledMCPServers(ctx context.Context, db *gorm.DB, userID uint) ([]MCPServer, error) {
	var items []MCPServer
	err := db.WithContext(ctx).Where("user_id = ? AND enabled = ?", userID, true).
		Order("id ASC").Find(&items).Error
	return items, err
}

// dalFindMCPServer 按 ID 与归属用户读取，避免越权。
func dalFindMCPServer(ctx context.Context, db *gorm.DB, userID, id uint) (*MCPServer, error) {
	var item MCPServer
	if err := db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).First(&item).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

// dalFindMCPServerByName 判断同用户内是否重名。
func dalFindMCPServerByName(ctx context.Context, db *gorm.DB, userID uint, name string) (*MCPServer, error) {
	var item MCPServer
	if err := db.WithContext(ctx).Where("user_id = ? AND name = ?", userID, name).First(&item).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

// dalCreateMCPServer 新建服务器记录。
// 用 Select("*") 强制写入所有字段：enabled 有 default:true，
// 否则 GORM 会把零值 false 当成「未设置」而落库成 true。
func dalCreateMCPServer(ctx context.Context, db *gorm.DB, item *MCPServer) error {
	return db.WithContext(ctx).Select("*").Create(item).Error
}

// dalSaveMCPServer 保存服务器记录。
func dalSaveMCPServer(ctx context.Context, db *gorm.DB, item *MCPServer) error {
	return db.WithContext(ctx).Save(item).Error
}

// MCPServerUpdate 是 MCP 服务器的部分更新；nil 表示不改该字段。
type MCPServerUpdate struct {
	Name      *string // 名称
	URL       *string // 端点
	Transport *string // 传输方式
	Headers   *string // 请求头 JSON
	Enabled   *bool   // 开关
}

// dalUpdateMCPServer 按字段更新服务器。
func dalUpdateMCPServer(ctx context.Context, db *gorm.DB, id uint, update MCPServerUpdate) error {
	fields := make(map[string]any, 5)
	if update.Name != nil {
		fields["name"] = *update.Name
	}
	if update.URL != nil {
		fields["url"] = *update.URL
	}
	if update.Transport != nil {
		fields["transport"] = *update.Transport
	}
	if update.Headers != nil {
		fields["headers_json"] = *update.Headers
	}
	if update.Enabled != nil {
		fields["enabled"] = *update.Enabled
	}
	if len(fields) == 0 {
		return nil
	}
	return db.WithContext(ctx).Model(&MCPServer{}).Where("id = ?", id).Updates(fields).Error
}

// dalRecordMCPProbe 记录一次探测结果。
func dalRecordMCPProbe(ctx context.Context, db *gorm.DB, id uint, toolCount int, lastErr string, at time.Time) error {
	return db.WithContext(ctx).Model(&MCPServer{}).Where("id = ?", id).Updates(map[string]any{
		"tool_count":      toolCount,
		"last_error":      lastErr,
		"last_checked_at": at,
	}).Error
}

// dalDeleteMCPServer 物理删除服务器。
func dalDeleteMCPServer(ctx context.Context, db *gorm.DB, userID, id uint) (int64, error) {
	result := db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).Delete(&MCPServer{})
	return result.RowsAffected, result.Error
}

// dalCountMCPServers 统计用户已有数量，用于配额校验。
func dalCountMCPServers(ctx context.Context, db *gorm.DB, userID uint) (int64, error) {
	var total int64
	err := db.WithContext(ctx).Model(&MCPServer{}).Where("user_id = ?", userID).Count(&total).Error
	return total, err
}

// ---------- Skill 数据访问 ----------

// dalListSkills 返回某用户的全部 Skill。
func dalListSkills(ctx context.Context, db *gorm.DB, userID uint) ([]Skill, error) {
	var items []Skill
	err := db.WithContext(ctx).Where("user_id = ?", userID).
		Order("created_at DESC, id DESC").Find(&items).Error
	return items, err
}

// dalListEnabledSkills 返回启用的 Skill，供注入提示词。
func dalListEnabledSkills(ctx context.Context, db *gorm.DB, userID uint) ([]Skill, error) {
	var items []Skill
	err := db.WithContext(ctx).Where("user_id = ? AND enabled = ?", userID, true).
		Order("id ASC").Find(&items).Error
	return items, err
}

// dalFindSkill 按 ID 与归属用户读取。
func dalFindSkill(ctx context.Context, db *gorm.DB, userID, id uint) (*Skill, error) {
	var item Skill
	if err := db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).First(&item).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

// dalCreateSkill 新建 Skill。
// 同样用 Select("*")，保证 enabled=false 也能正确落库。
func dalCreateSkill(ctx context.Context, db *gorm.DB, item *Skill) error {
	return db.WithContext(ctx).Select("*").Create(item).Error
}

// SkillUpdate 是 Skill 的部分更新。
type SkillUpdate struct {
	Name    *string // 名称
	Enabled *bool   // 开关
}

// dalUpdateSkill 按字段更新 Skill。
func dalUpdateSkill(ctx context.Context, db *gorm.DB, id uint, update SkillUpdate) error {
	fields := make(map[string]any, 2)
	if update.Name != nil {
		fields["name"] = *update.Name
	}
	if update.Enabled != nil {
		fields["enabled"] = *update.Enabled
	}
	if len(fields) == 0 {
		return nil
	}
	return db.WithContext(ctx).Model(&Skill{}).Where("id = ?", id).Updates(fields).Error
}

// dalDeleteSkill 物理删除 Skill。
func dalDeleteSkill(ctx context.Context, db *gorm.DB, userID, id uint) (int64, error) {
	result := db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).Delete(&Skill{})
	return result.RowsAffected, result.Error
}

// dalCountSkills 统计用户已有 Skill 数量。
func dalCountSkills(ctx context.Context, db *gorm.DB, userID uint) (int64, error) {
	var total int64
	err := db.WithContext(ctx).Model(&Skill{}).Where("user_id = ?", userID).Count(&total).Error
	return total, err
}
