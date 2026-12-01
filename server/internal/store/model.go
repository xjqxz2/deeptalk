// Package store 提供每个用户的私有键值存储，用于保存 MCP 的 Cookie、Token
// 这类需要跨会话复用的数据；总量按用户限额（默认 1MB），由 AI 通过工具读写。
package store

import (
	"context"
	"time"

	"gorm.io/gorm"
)

// Entry 是一条用户私有数据。
type Entry struct {
	ID        uint      `gorm:"primaryKey" json:"id"`                                         // 主键
	UserID    uint      `gorm:"index:idx_store_user_key,unique;not null" json:"-"`            // 归属用户
	Key       string    `gorm:"size:128;index:idx_store_user_key,unique;not null" json:"key"` // 键，同一用户内唯一
	Value     string    `gorm:"type:text;not null" json:"-"`                                  // 加密后的值（AES-GCM，不落明文）
	Size      int       `gorm:"not null;default:0" json:"size"`                               // 明文字节数，用于配额统计
	Note      string    `gorm:"size:255;not null;default:''" json:"note"`                     // 备注，便于人和模型识别用途
	CreatedAt time.Time `json:"created_at"`                                                   // 创建时间
	UpdatedAt time.Time `json:"updated_at"`                                                   // 更新时间
}

// Migrate 建表。
func Migrate(db *gorm.DB) error {
	return db.AutoMigrate(&Entry{})
}

// dalFind 读取一条记录；不存在返回 gorm.ErrRecordNotFound。
func dalFind(ctx context.Context, db *gorm.DB, userID uint, key string) (*Entry, error) {
	var entry Entry
	if err := db.WithContext(ctx).Where("user_id = ? AND key = ?", userID, key).First(&entry).Error; err != nil {
		return nil, err
	}
	return &entry, nil
}

// dalList 按前缀列出用户的记录，按更新时间倒序。
func dalList(ctx context.Context, db *gorm.DB, userID uint, prefix string) ([]Entry, error) {
	var items []Entry
	query := db.WithContext(ctx).Where("user_id = ?", userID)
	if prefix != "" {
		query = query.Where("key LIKE ?", prefix+"%")
	}
	err := query.Order("updated_at DESC").Find(&items).Error
	return items, err
}

// dalUpsert 写入或覆盖一条记录。
func dalUpsert(ctx context.Context, db *gorm.DB, entry *Entry) error {
	var existing Entry
	err := db.WithContext(ctx).Where("user_id = ? AND key = ?", entry.UserID, entry.Key).First(&existing).Error
	if err == nil {
		entry.ID = existing.ID
		entry.CreatedAt = existing.CreatedAt
		return db.WithContext(ctx).Model(&Entry{}).Where("id = ?", existing.ID).Updates(map[string]any{
			"value":      entry.Value,
			"size":       entry.Size,
			"note":       entry.Note,
			"updated_at": time.Now(),
		}).Error
	}
	if err != gorm.ErrRecordNotFound {
		return err
	}
	return db.WithContext(ctx).Select("*").Create(entry).Error
}

// dalDelete 删除一条记录，返回是否真的删掉了。
func dalDelete(ctx context.Context, db *gorm.DB, userID uint, key string) (bool, error) {
	result := db.WithContext(ctx).Where("user_id = ? AND key = ?", userID, key).Delete(&Entry{})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}

// dalUsage 统计用户已占用的字节数。
func dalUsage(ctx context.Context, db *gorm.DB, userID uint) (int64, error) {
	var total int64
	err := db.WithContext(ctx).Model(&Entry{}).Where("user_id = ?", userID).
		Select("COALESCE(SUM(size), 0)").Scan(&total).Error
	return total, err
}
