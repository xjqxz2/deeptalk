// Package push 负责 PWA 的 Web Push：保存订阅、生成 VAPID 密钥、在对话完成时推送通知。
//
// 为什么必须由服务端推：iOS 把后台页面的 JS 挂起，页面前端算出来的「生成完了」
// 在用户切走之后根本跑不到。而且 iOS 16.4+ 的 PWA 只支持标准 Web Push，
// 不支持 `new Notification()`，通知必须由 Service Worker 显示。
package push

import (
	"time"

	"gorm.io/gorm"
)

// Subscription 是一条浏览器推送订阅。
//
// 同一个用户可能有多条：手机 PWA、桌面 Chrome 各一条。
// endpoint 由浏览器推送服务分配，全局唯一，重复订阅要覆盖而不是插入。
type Subscription struct {
	ID        uint   `gorm:"primaryKey"`
	UserID    uint   `gorm:"index;not null"`
	Endpoint  string `gorm:"size:512;not null;uniqueIndex"` // 推送端点（含推送服务分配的 token）
	P256DH    string `gorm:"size:255;not null"`             // 浏览器公钥
	Auth      string `gorm:"size:128;not null"`             // 认证密钥
	UserAgent string `gorm:"size:255;not null;default:''"`  // 便于用户识别是哪台设备
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Keys 保存 VAPID 密钥对（只有一行）。
//
// 私钥加密存库：换了密钥所有已订阅的设备都会失效，所以它必须跟着数据走，
// 不能每次启动重新生成。
type Keys struct {
	ID         uint   `gorm:"primaryKey"`
	PublicKey  string `gorm:"size:128;not null"` // 给前端订阅时用（base64url 无填充）
	PrivateKey string `gorm:"size:512;not null"` // 加密后的私钥
	CreatedAt  time.Time
}

// Migrate 建表。
func Migrate(db *gorm.DB) error {
	return db.AutoMigrate(&Subscription{}, &Keys{})
}

// dalListSubscriptions 取某个用户的全部订阅。
func dalListSubscriptions(db *gorm.DB, userID uint) ([]Subscription, error) {
	var rows []Subscription
	err := db.Where("user_id = ?", userID).Find(&rows).Error
	return rows, err
}

// dalCreateSubscription 写入订阅；endpoint 已存在时更新密钥（浏览器会轮换）。
func dalCreateSubscription(db *gorm.DB, row *Subscription) error {
	var existing []Subscription
	if err := db.Where("endpoint = ?", row.Endpoint).Limit(1).Find(&existing).Error; err != nil {
		return err
	}
	if len(existing) > 0 {
		// 同一个端点换了账号登录：把归属改成新用户
		return db.Model(&Subscription{}).Where("id = ?", existing[0].ID).
			Updates(map[string]any{
				"user_id":    row.UserID,
				"p256dh":     row.P256DH,
				"auth":       row.Auth,
				"user_agent": row.UserAgent,
			}).Error
	}
	return db.Create(row).Error
}

// dalDeleteSubscription 按端点删除订阅（用户关通知或订阅已失效）。
func dalDeleteSubscription(db *gorm.DB, userID uint, endpoint string) error {
	return db.Where("user_id = ? AND endpoint = ?", userID, endpoint).Delete(&Subscription{}).Error
}

// dalDeleteSubscriptionByEndpoint 按端点删除（推送服务返回 404/410 时清理）。
func dalDeleteSubscriptionByEndpoint(db *gorm.DB, endpoint string) error {
	return db.Where("endpoint = ?", endpoint).Delete(&Subscription{}).Error
}

// dalLoadKeys 读 VAPID 密钥；没有时返回 nil。
func dalLoadKeys(db *gorm.DB) (*Keys, error) {
	var rows []Keys
	if err := db.Limit(1).Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// dalSaveKeys 保存 VAPID 密钥。
func dalSaveKeys(db *gorm.DB, row *Keys) error {
	return db.Create(row).Error
}
