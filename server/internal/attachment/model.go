// Package attachment 负责会话图片附件的落盘、归属校验与读取。
// 只接受常见位图格式；文件名与存储名分离，存储名由服务端随机生成。
package attachment

import (
	"context"
	"time"

	"gorm.io/gorm"
)

// MaxFilesPerMessage 限制单条消息的图片数量，避免上游上下文与请求体过大。
const MaxFilesPerMessage = 4

// Attachment 是用户上传的一张图片。
type Attachment struct {
	ID          uint      `gorm:"primaryKey"`                    // 主键
	UserID      uint      `gorm:"index;not null"`                // 上传者
	MessageID   uint      `gorm:"index;not null;default:0"`      // 关联消息；0 表示尚未发送
	Name        string    `gorm:"size:190;not null"`             // 原始文件名（仅展示）
	MIME        string    `gorm:"size:64;not null"`              // 服务端探测的 MIME
	Size        int64     `gorm:"not null;default:0"`            // 字节数
	Width       int       `gorm:"not null;default:0"`            // 像素宽
	Height      int       `gorm:"not null;default:0"`            // 像素高
	Text        string    `gorm:"type:text"`                     // 文档正文（图片为空），注入上下文用
	StorageName string    `gorm:"size:128;not null;uniqueIndex"` // 落盘文件名，不含路径
	CreatedAt   time.Time `gorm:"index"`                         // 上传时间
}

// Info 是返回给前端的附件元数据。
type Info struct {
	ID     uint   `json:"id"`
	Name   string `json:"name"`
	MIME   string `json:"mime"`
	Size   int64  `json:"size"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	URL    string `json:"url"`
	// Kind 是前端展示用的类别：image / document
	Kind string `json:"kind"`
	// Chars 是文档抽到的正文字符数（图片恒为 0），用于提示「已读取 / 未能读取」
	Chars int `json:"chars"`
}

// Asset 是服务端内部使用的附件（带绝对路径，不直接序列化）。
type Asset struct {
	Info Info
	Path string
	// Text 是文档正文（图片为空）：注入上下文时用。
	Text string
}

// Migrate 创建附件表。
func Migrate(db *gorm.DB) error {
	return db.AutoMigrate(&Attachment{})
}

// dalCreateAttachment 写入一条附件记录。
func dalCreateAttachment(ctx context.Context, db *gorm.DB, row *Attachment) error {
	return db.WithContext(ctx).Create(row).Error
}

// dalFindAttachments 按用户与 ID 集合读取附件。
func dalFindAttachments(ctx context.Context, db *gorm.DB, userID uint, ids []uint) ([]Attachment, error) {
	var rows []Attachment
	err := db.WithContext(ctx).Where("user_id = ? AND id IN ?", userID, ids).Find(&rows).Error
	return rows, err
}

// dalAttachToMessage 把附件关联到消息，返回受影响行数。
func dalAttachToMessage(ctx context.Context, db *gorm.DB, userID, messageID uint, ids []uint) (int64, error) {
	result := db.WithContext(ctx).Model(&Attachment{}).
		Where("user_id = ? AND id IN ?", userID, ids).
		Update("message_id", messageID)
	return result.RowsAffected, result.Error
}

// dalFindAttachment 按用户与 ID 读取单条附件。
func dalFindAttachment(ctx context.Context, db *gorm.DB, userID, id uint) (*Attachment, error) {
	var row Attachment
	if err := db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).First(&row).Error; err != nil {
		return nil, err
	}
	return &row, nil
}
