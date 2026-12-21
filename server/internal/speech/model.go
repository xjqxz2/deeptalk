package speech

import (
	"context"
	"time"

	"gorm.io/gorm"
)

// Usage 记录一次成功语音转写的音频时长，用于后台按每时/每天/每月/每年统计。
//
// 只记录成功转写的请求：失败请求没有产生转写结果、上游不计费；取消或未上传的录音
// 不会形成请求。时长同时保留毫秒与「向上取整到秒」的计费秒数，与 DeepSeek ASR 的
// 计费口径（不足 1 秒按 1 秒）一致，便于核对费用。
type Usage struct {
	ID              uint      `gorm:"primaryKey"`     // 主键
	UserID          uint      `gorm:"index;not null"` // 提交用户；0 表示无法归属（正常请求不会出现）
	DurationMS      int       `gorm:"not null"`       // 音频实际时长（毫秒），优先用上游返回的 duration_ms
	BillableSeconds int       `gorm:"not null"`       // 计费秒数：ceil(DurationMS/1000)，不足 1 秒按 1 秒
	CreatedAt       time.Time `gorm:"index"`          // 记录时间（服务器本地时区；统计分桶按该时区）
}

// TableName 固定语音用量表名，避免 GORM 默认复数名（usages）过于泛化、将来与其它模块撞名。
func (Usage) TableName() string {
	return "speech_usages"
}

// Migrate 创建语音用量表。
func Migrate(db *gorm.DB) error {
	return db.AutoMigrate(&Usage{})
}

// dalCreateUsage 写入一条语音用量记录。
func dalCreateUsage(ctx context.Context, db *gorm.DB, usage *Usage) error {
	return db.WithContext(ctx).Create(usage).Error
}

// dalListUsageSince 读取某时间点之后的全部语音用量记录（只取统计所需列）。
// 按时间升序返回，便于上层按时间桶聚合；窗口外与未来的记录由上层兜底忽略。
func dalListUsageSince(ctx context.Context, db *gorm.DB, since time.Time) ([]Usage, error) {
	var rows []Usage
	err := db.WithContext(ctx).
		Select("duration_ms", "billable_seconds", "created_at").
		Where("created_at >= ?", since).
		Order("created_at ASC").
		Find(&rows).Error
	return rows, err
}
