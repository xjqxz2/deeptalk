package store

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"deeptalk/internal/provider"

	"gorm.io/gorm"
)

// 业务错误。
var (
	ErrNotFound     = errors.New("entry not found")        // 键不存在
	ErrInvalidKey   = errors.New("invalid key")            // 键名不合法
	ErrInvalidValue = errors.New("invalid value")          // 值超长
	ErrQuota        = errors.New("storage quota exceeded") // 超出总量限额
)

const (
	// QuotaBytes 是每个用户的总存储上限：1MB。
	// 只用来存 Cookie、Token、少量配置这类小数据，1MB 足够，也避免被当成网盘。
	QuotaBytes = 1 << 20
	// MaxValueBytes 是单条值的上限：64KB，避免一条就把配额吃光。
	MaxValueBytes = 64 << 10
	// MaxNoteRunes 是备注长度上限。
	MaxNoteRunes = 120
)

// keyPattern 限制键名形态：字母数字与 . _ : - /，便于按前缀组织。
var keyPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$`)

// Service 提供用户私有存储的读写。
type Service struct {
	db     *gorm.DB
	secret string // 用于加密值，来自 DEEPTALK_SECRET
}

// NewService 创建服务。secret 用于 AES-GCM 加密，**不能为空**。
func NewService(db *gorm.DB, secret string) *Service {
	return &Service{db: db, secret: secret}
}

// Info 是一条记录的元信息，不带明文值。
type Info struct {
	Key       string `json:"key"`        // 键名
	Size      int    `json:"size"`       // 明文字节数
	Note      string `json:"note"`       // 备注
	UpdatedAt string `json:"updated_at"` // 更新时间（RFC3339）
}

// Usage 汇总一个用户的用量。
type Usage struct {
	Used  int64 `json:"used"`  // 已用字节
	Quota int64 `json:"quota"` // 总配额
}

// Usage 返回当前用户的用量。
func (s *Service) Usage(ctx context.Context, userID uint) (Usage, error) {
	used, err := dalUsage(ctx, s.db, userID)
	if err != nil {
		return Usage{}, err
	}
	return Usage{Used: used, Quota: QuotaBytes}, nil
}

// List 列出记录；prefix 为空表示全部。返回值不含明文，避免把密钥整批倒给模型。
func (s *Service) List(ctx context.Context, userID uint, prefix string) ([]Info, error) {
	items, err := dalList(ctx, s.db, userID, strings.TrimSpace(prefix))
	if err != nil {
		return nil, err
	}
	out := make([]Info, 0, len(items))
	for i := range items {
		out = append(out, Info{
			Key: items[i].Key, Size: items[i].Size, Note: items[i].Note,
			UpdatedAt: items[i].UpdatedAt.Format("2006-01-02 15:04:05"),
		})
	}
	return out, nil
}

// Get 读取一条记录的明文值。
func (s *Service) Get(ctx context.Context, userID uint, key string) (string, string, error) {
	key = strings.TrimSpace(key)
	if !keyPattern.MatchString(key) {
		return "", "", ErrInvalidKey
	}
	entry, err := dalFind(ctx, s.db, userID, key)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", "", ErrNotFound
	}
	if err != nil {
		return "", "", err
	}
	plain, err := provider.DecryptAPIKey(s.secret, entry.Value)
	if err != nil {
		return "", "", err
	}
	return plain, entry.Note, nil
}

// Set 写入或覆盖一条记录，写入前校验单条大小与总量配额。
func (s *Service) Set(ctx context.Context, userID uint, key, value, note string) (Info, error) {
	key = strings.TrimSpace(key)
	if !keyPattern.MatchString(key) {
		return Info{}, ErrInvalidKey
	}
	size := len(value)
	if size == 0 {
		return Info{}, ErrInvalidValue
	}
	if size > MaxValueBytes {
		return Info{}, fmt.Errorf("%w：单条最多 %d 字节", ErrInvalidValue, MaxValueBytes)
	}
	if utf8.RuneCountInString(note) > MaxNoteRunes {
		note = string([]rune(note)[:MaxNoteRunes])
	}
	// 覆盖已有键时，先扣掉旧值占用再判断，避免重复写同一个键反而撞配额
	used, err := dalUsage(ctx, s.db, userID)
	if err != nil {
		return Info{}, err
	}
	if previous, findErr := dalFind(ctx, s.db, userID, key); findErr == nil {
		used -= int64(previous.Size)
	} else if !errors.Is(findErr, gorm.ErrRecordNotFound) {
		return Info{}, findErr
	}
	if used+int64(size) > QuotaBytes {
		return Info{}, fmt.Errorf("%w：已用 %d 字节 / 上限 %d 字节", ErrQuota, used, QuotaBytes)
	}
	encrypted, err := provider.EncryptAPIKey(s.secret, value)
	if err != nil {
		return Info{}, err
	}
	entry := &Entry{UserID: userID, Key: key, Value: encrypted, Size: size, Note: note}
	if err := dalUpsert(ctx, s.db, entry); err != nil {
		return Info{}, err
	}
	saved, err := dalFind(ctx, s.db, userID, key)
	if err != nil {
		return Info{}, err
	}
	return Info{
		Key: saved.Key, Size: saved.Size, Note: saved.Note,
		UpdatedAt: saved.UpdatedAt.Format("2006-01-02 15:04:05"),
	}, nil
}

// Delete 删除一条记录。
func (s *Service) Delete(ctx context.Context, userID uint, key string) error {
	key = strings.TrimSpace(key)
	if !keyPattern.MatchString(key) {
		return ErrInvalidKey
	}
	deleted, err := dalDelete(ctx, s.db, userID, key)
	if err != nil {
		return err
	}
	if !deleted {
		return ErrNotFound
	}
	return nil
}
