// Package memory 管理「小橘对你的了解」：从对话里提炼出的长期记忆。
//
// 设计取舍：
//   - **结构化成条，不是一整块文本**：用户要能逐条看、逐条删。一整块 markdown 无法让人
//     确认「它到底记住了什么」，也没法只删掉记错的那一条。
//   - **带来源**：每条记忆记下来自哪个会话，用户看到"它怎么知道的"才敢用。
//   - **有上限**：记忆会进系统提示，必须限条数与字数，否则越用越贵越慢。
package memory

import (
	"time"

	"gorm.io/gorm"
)

// 记忆类别。分类不是为了好看，是为了注入时能按重要性取舍。
const (
	KindProfile  = "profile"    // 身份、职业、背景（长期稳定）
	KindPrefer   = "preference" // 偏好与口味（喜欢什么、讨厌什么）
	KindProject  = "project"    // 正在做的事、项目、目标
	KindRoutine  = "routine"    // 习惯与日常安排
	KindRelation = "relation"   // 相关的人（家人、同事，只记称呼与关系）
	KindOther    = "other"      // 其它值得一提的
	// KindStyle 是「该怎么跟他说话」：语气、长度、称呼、要不要客套。
	// 单独一类是因为它影响的是**表达方式**而不是内容事实，
	// 注入时要写成行为指令（「你应当……」）而不是百科条目。
	KindStyle = "style"
)

// 上限：记忆进系统提示，必须封顶。
const (
	MaxItems     = 80  // 单用户最多 80 条
	MaxItemRunes = 200 // 单条最多 200 字
)

// 官方支持的类别集合，用于校验模型输出。
var validKinds = map[string]bool{
	KindProfile: true, KindPrefer: true, KindProject: true,
	KindRoutine: true, KindRelation: true, KindOther: true, KindStyle: true,
}

// MaxStyleItems 限制风格条目数。
//
// 风格越写越多会互相矛盾（「要简短」与「要多解释细节」），
// 条目太多模型也不知道听哪条。留十几条足够描述一个人。
const MaxStyleItems = 12

// Memory 是一条长期记忆。
type Memory struct {
	ID     uint   `gorm:"primaryKey" json:"id"`
	UserID uint   `gorm:"index;not null" json:"-"`
	Kind   string `gorm:"size:16;not null;default:'other'" json:"kind"`
	Text   string `gorm:"size:400;not null" json:"text"`
	Pinned bool   `gorm:"not null;default:false" json:"pinned"` // 用户手动固定，自动整理不会删除
	// SourceConversationID 记下来源会话，便于用户确认这条记忆是怎么来的
	SourceConversationID uint      `gorm:"not null;default:0" json:"source_conversation_id"`
	CreatedAt            time.Time `json:"created_at"`
	UpdatedAt            time.Time `json:"updated_at"`
}

// Profile 是每个用户的记忆开关与整理状态（一人一行）。
type Profile struct {
	ID     uint `gorm:"primaryKey"`
	UserID uint `gorm:"uniqueIndex;not null"`
	// Enabled 控制「自动学习」：关闭后不再从新对话里提炼，已有记忆保留
	Enabled bool `gorm:"not null;default:true"`
	// Inject 控制「对话中注入」：关闭后小橘不会带记忆回答，但记忆本身不删。
	// 与 Enabled 分开：这两件事用户会分别想关——有人愿意它继续学、只是这轮不想被影响，
	// 也有人干脆不想让它再记新的。
	Inject    bool      `gorm:"not null;default:true"`
	LastRun   time.Time // 上次整理时间，用于限流
	Dirty     bool      `gorm:"not null;default:false;index"` // 有新对话待整理
	LastError string    `gorm:"size:255;not null;default:''"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Migrate 建表。
func Migrate(db *gorm.DB) error {
	return db.AutoMigrate(&Memory{}, &Profile{})
}

// dalList 取某个用户的全部记忆，固定的排在前面。
func dalList(db *gorm.DB, userID uint) ([]Memory, error) {
	var rows []Memory
	err := db.Where("user_id = ?", userID).
		Order("pinned DESC, updated_at DESC").
		Find(&rows).Error
	return rows, err
}

// dalCreate 写入一条记忆。
func dalCreate(db *gorm.DB, row *Memory) error {
	return db.Create(row).Error
}

// dalDelete 删除某用户的一条记忆（带归属校验）。
func dalDelete(db *gorm.DB, userID, id uint) (int64, error) {
	out := db.Where("id = ? AND user_id = ?", id, userID).Delete(&Memory{})
	return out.RowsAffected, out.Error
}

// dalUpdateText 改一条记忆的正文（用户手动修正）。
func dalUpdateText(db *gorm.DB, userID, id uint, text string, kind string) error {
	updates := map[string]any{"text": text}
	if validKinds[kind] {
		updates["kind"] = kind
	}
	return db.Model(&Memory{}).Where("id = ? AND user_id = ?", id, userID).Updates(updates).Error
}

// dalCount 统计条数，用于封顶判断。
func dalCount(db *gorm.DB, userID uint) (int64, error) {
	var total int64
	err := db.Model(&Memory{}).Where("user_id = ?", userID).Count(&total).Error
	return total, err
}

// dalOldest 取最旧的非固定记忆，条数超限时淘汰。
func dalOldest(db *gorm.DB, userID uint, limit int) ([]Memory, error) {
	var rows []Memory
	err := db.Where("user_id = ? AND pinned = ?", userID, false).
		Order("updated_at ASC").Limit(limit).Find(&rows).Error
	return rows, err
}

// dalProfile 读用户状态，没有就建一行默认值。
func dalProfile(db *gorm.DB, userID uint) (*Profile, error) {
	var rows []Profile
	if err := db.Where("user_id = ?", userID).Limit(1).Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) > 0 {
		return &rows[0], nil
	}
	row := &Profile{UserID: userID, Enabled: true, Inject: true, CreatedAt: time.Now()}
	if err := db.Create(row).Error; err != nil {
		return nil, err
	}
	return row, nil
}

// dalSetInject 开关「对话中注入」。
func dalSetInject(db *gorm.DB, userID uint, inject bool) error {
	if _, err := dalProfile(db, userID); err != nil {
		return err
	}
	return db.Model(&Profile{}).Where("user_id = ?", userID).Update("inject", inject).Error
}

// dalDirtyUsers 取出待整理的用户（限流与批量上限由调用方控制）。
func dalDirtyUsers(db *gorm.DB, before time.Time, limit int) ([]Profile, error) {
	var rows []Profile
	err := db.Where("dirty = ? AND enabled = ? AND last_run < ?", true, true, before).
		Order("last_run ASC").Limit(limit).Find(&rows).Error
	return rows, err
}

// dalMarkDirty 标记用户有新对话待整理。
func dalMarkDirty(db *gorm.DB, userID uint) error {
	// 先确保有这一行
	if _, err := dalProfile(db, userID); err != nil {
		return err
	}
	return db.Model(&Profile{}).Where("user_id = ?", userID).Update("dirty", true).Error
}

// dalFinishRun 记录一次整理结果。
func dalFinishRun(db *gorm.DB, userID uint, errText string) error {
	return db.Model(&Profile{}).Where("user_id = ?", userID).Updates(map[string]any{
		"dirty":      false,
		"last_run":   time.Now(),
		"last_error": errText,
	}).Error
}

// dalSetEnabled 开关自动学习。
func dalSetEnabled(db *gorm.DB, userID uint, enabled bool) error {
	if _, err := dalProfile(db, userID); err != nil {
		return err
	}
	return db.Model(&Profile{}).Where("user_id = ?", userID).Update("enabled", enabled).Error
}
