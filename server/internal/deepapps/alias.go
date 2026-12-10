package deepapps

import (
	"time"

	"gorm.io/gorm"
)

// Alias 是应用在小橘里的显示名。
//
// 为什么需要它：deepapps 没有重命名工具（工具集里只有 create/put_files/deploy/
// start/stop/restart/rollback/logs/delete/reconcile），它的 REST 网关也只做反代、
// 没有管理接口。而用户希望在桌面式的应用面板里右键改名。
//
// 所以改名做成**小橘侧的显示别名**：只影响面板与列表里的名字，deepapps 里
// 仍然是创建时的名字。界面上必须把这个差别说清楚，否则用户会以为改的是应用本身。
type Alias struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	AppID     string    `gorm:"size:64;not null;uniqueIndex" json:"app_id"`
	Owner     uint      `gorm:"index;not null" json:"owner"`
	Name      string    `gorm:"size:64;not null" json:"name"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// MigrateAlias 建别名表。
// 单独一个函数是因为 deepapps 本身不持有数据库，装配时按需调用。
func MigrateAlias(db *gorm.DB) error {
	return db.AutoMigrate(&Alias{})
}

// dalListAliases 取某个用户的所有别名，返回 app_id → name。
func dalListAliases(db *gorm.DB, owner uint) (map[string]string, error) {
	var rows []Alias
	if err := db.Where("owner = ?", owner).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, row := range rows {
		out[row.AppID] = row.Name
	}
	return out, nil
}

// dalUpsertAlias 写入或更新一个别名；name 为空表示删除别名（恢复原名）。
func dalUpsertAlias(db *gorm.DB, owner uint, appID, name string) error {
	if name == "" {
		return db.Where("owner = ? AND app_id = ?", owner, appID).Delete(&Alias{}).Error
	}
	var rows []Alias
	if err := db.Where("owner = ? AND app_id = ?", owner, appID).Limit(1).Find(&rows).Error; err != nil {
		return err
	}
	if len(rows) == 0 {
		return db.Create(&Alias{AppID: appID, Owner: owner, Name: name}).Error
	}
	return db.Model(&Alias{}).Where("id = ?", rows[0].ID).Update("name", name).Error
}
