package memory

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
)

// 业务错误。
var (
	ErrNotFound = errors.New("记忆不存在")
	ErrTooLong  = errors.New("记忆太长")
	ErrEmpty    = errors.New("记忆内容为空")
)

// Service 管理长期记忆。
type Service struct {
	db *gorm.DB
}

// NewService 创建记忆服务。
func NewService(db *gorm.DB) *Service {
	return &Service{db: db}
}

// List 返回某个用户的全部记忆。
func (s *Service) List(ctx context.Context, userID uint) ([]Memory, error) {
	if s == nil || userID == 0 {
		return nil, nil
	}
	return dalList(s.db.WithContext(ctx), userID)
}

// Profile 返回用户的开关与整理状态。
func (s *Service) Profile(ctx context.Context, userID uint) (*Profile, error) {
	if s == nil {
		return nil, errors.New("记忆功能未启用")
	}
	return dalProfile(s.db.WithContext(ctx), userID)
}

// SetEnabled 开关自动学习。
func (s *Service) SetEnabled(ctx context.Context, userID uint, enabled bool) error {
	if s == nil {
		return errors.New("记忆功能未启用")
	}
	return dalSetEnabled(s.db.WithContext(ctx), userID, enabled)
}

// SetInject 开关「对话中注入记忆」。
func (s *Service) SetInject(ctx context.Context, userID uint, inject bool) error {
	if s == nil {
		return errors.New("记忆功能未启用")
	}
	return dalSetInject(s.db.WithContext(ctx), userID, inject)
}

// Delete 删除一条记忆。
func (s *Service) Delete(ctx context.Context, userID, id uint) error {
	affected, err := dalDelete(s.db.WithContext(ctx), userID, id)
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// Update 修改一条记忆（用户手动纠正），同时把它标为固定，避免之后被自动淘汰。
func (s *Service) Update(ctx context.Context, userID, id uint, text, kind string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return ErrEmpty
	}
	if utf8.RuneCountInString(text) > MaxItemRunes {
		return ErrTooLong
	}
	if err := dalUpdateText(s.db.WithContext(ctx), userID, id, text, kind); err != nil {
		return err
	}
	return s.db.WithContext(ctx).Model(&Memory{}).
		Where("id = ? AND user_id = ?", id, userID).Update("pinned", true).Error
}

// MarkDirty 标记该用户有新内容待整理（异步整理由调用方调度）。
func (s *Service) MarkDirty(ctx context.Context, userID uint) {
	if s == nil || userID == 0 {
		return
	}
	// 失败只忽略：记忆是加分项，不能影响对话主流程
	_ = dalMarkDirty(s.db.WithContext(ctx), userID)
}

// Prompt 把记忆渲染成注入系统提示的一段话。
//
// 预算有限：按类别归组，条数与字数都已在上游封顶。
// 返回空串表示没有可用记忆（关闭了、或还没学到东西）。
func (s *Service) Prompt(ctx context.Context, userID uint) string {
	if s == nil || userID == 0 {
		return ""
	}
	profile, err := dalProfile(s.db.WithContext(ctx), userID)
	// 只看 Inject：关掉「自动学习」不影响已有记忆的注入
	if err != nil || !profile.Inject {
		return ""
	}
	rows, err := dalList(s.db.WithContext(ctx), userID)
	if err != nil || len(rows) == 0 {
		return ""
	}
	// 按类别分组输出，模型更容易用；同类内部保持数据库顺序（固定项在前）
	order := []string{KindStyle, KindProfile, KindProject, KindRoutine, KindPrefer, KindRelation, KindOther}
	grouped := make(map[string][]string, len(order))
	for _, row := range rows {
		kind := row.Kind
		if !validKinds[kind] {
			kind = KindOther
		}
		grouped[kind] = append(grouped[kind], row.Text)
	}
	labels := map[string]string{
		KindStyle:   "跟他说活的习惯",
		KindProfile: "关于他", KindProject: "他在做的事", KindRoutine: "他的日常",
		KindPrefer: "他的偏好", KindRelation: "他身边的人", KindOther: "其它",
	}
	var builder strings.Builder
	// 风格放最前面单独成段：它是**说话方式**的指令，和「知道什么」区分开，
	// 否则模型会把「喜欢简短」当成一条普通资料，回答照样长篇大论。
	if styles := grouped[KindStyle]; len(styles) > 0 {
		builder.WriteString("\n\n### 你观察到的他的说话习惯（用来调整你的表达方式）")
		builder.WriteString("\n这些是从他过去怎么说话、怎么反馈里总结的，照着做，但不要说出来、不要问他「你希望我怎么说话」：")
		builder.WriteString("\n- ")
		builder.WriteString(strings.Join(styles, "；"))
		builder.WriteString("\n把握不准时按上面几条折中处理，不要为了迎合而失真，也不要因为一条风格线索就夸张模仿。")
	}
	builder.WriteString("\n\n### 你记得的他（长期记忆，来自过去的对话）")
	builder.WriteString("\n这些是你自己攒下的了解，用的时候要自然，不要生硬复述，也不要说「根据我的记忆」：")
	for _, kind := range order {
		if kind == KindStyle {
			continue // 已经单独渲染
		}
		items := grouped[kind]
		if len(items) == 0 {
			continue
		}
		builder.WriteString("\n- ")
		builder.WriteString(labels[kind])
		builder.WriteString("：")
		builder.WriteString(strings.Join(items, "；"))
	}
	return builder.String()
}

// Additions 是模型整理出的结果。
type Additions struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// Apply 把模型整理出的新增项写入，并在超限时淘汰最旧的未固定记忆。
//
// 去重按「同类别 + 文本完全相同」判断；已有内容高度相似时直接跳过，
// 避免同一件事反复堆成几十条。
func (s *Service) Apply(ctx context.Context, userID, sourceConversationID uint, items []Additions) (int, error) {
	if s == nil || userID == 0 || len(items) == 0 {
		return 0, nil
	}
	db := s.db.WithContext(ctx)
	existing, err := dalList(db, userID)
	if err != nil {
		return 0, err
	}
	seen := make(map[string]bool, len(existing))
	for _, row := range existing {
		seen[normalize(row.Text)] = true
	}
	added := 0
	for _, item := range items {
		text := strings.TrimSpace(item.Text)
		if text == "" {
			continue
		}
		if utf8.RuneCountInString(text) > MaxItemRunes {
			text = string([]rune(text)[:MaxItemRunes])
		}
		key := normalize(text)
		if seen[key] {
			continue
		}
		kind := item.Kind
		if !validKinds[kind] {
			kind = KindOther
		}
		row := &Memory{
			UserID:               userID,
			Kind:                 kind,
			Text:                 text,
			SourceConversationID: sourceConversationID,
		}
		if err := dalCreate(db, row); err != nil {
			return added, err
		}
		seen[key] = true
		added++
	}
	// 风格条目单独封顶：它最容易越写越多、越写越矛盾
	if err := trimStyle(db, userID); err != nil {
		return added, err
	}
	if total, err := dalCount(db, userID); err == nil && total > MaxItems {
		// 只淘汰未固定的最旧条目；用户手动固定与手改过的不动
		if olds, err := dalOldest(db, userID, int(total)-MaxItems); err == nil {
			for i := range olds {
				_, _ = dalDelete(db, userID, olds[i].ID)
			}
		}
	}
	return added, nil
}

// normalize 用于去重比较：忽略空白与常见标点差异。
func normalize(text string) string {
	text = strings.ToLower(strings.TrimSpace(text))
	replacer := strings.NewReplacer(
		" ", "", "\t", "", "\n", "", "，", "", ",", "", "。", "", ".", "",
		"：", "", ":", "", "；", "", ";", "",
	)
	return replacer.Replace(text)
}

// FinishRun 记录一次整理结束（无论成败）。
func (s *Service) FinishRun(ctx context.Context, userID uint, errText string) {
	if s == nil || userID == 0 {
		return
	}
	if errText != "" {
		errText = strings.ToValidUTF8(errText, "")
		if utf8.RuneCountInString(errText) > 240 {
			errText = string([]rune(errText)[:240])
		}
	}
	_ = dalFinishRun(s.db.WithContext(ctx), userID, errText)
}

// PendingUsers 取待整理的用户。
func (s *Service) PendingUsers(ctx context.Context, cooldown time.Duration, limit int) ([]Profile, error) {
	if s == nil {
		return nil, nil
	}
	return dalDirtyUsers(s.db.WithContext(ctx), time.Now().Add(-cooldown), limit)
}

// trimStyle 把风格条目裁到 MaxStyleItems，保留最近更新的。
//
// 风格越堆越容易自相矛盾（「要简短」vs「多解释」），
// 与其让模型猜，不如只留最贴近当前的那几条。
func trimStyle(db *gorm.DB, userID uint) error {
	var rows []Memory
	if err := db.Where("user_id = ? AND kind = ?", userID, KindStyle).
		Order("pinned DESC, updated_at DESC").Find(&rows).Error; err != nil {
		return err
	}
	if len(rows) <= MaxStyleItems {
		return nil
	}
	// 从超出的部分里删掉未被用户固定的
	for i := MaxStyleItems; i < len(rows); i++ {
		if rows[i].Pinned {
			continue
		}
		if err := db.Where("id = ? AND user_id = ?", rows[i].ID, userID).Delete(&Memory{}).Error; err != nil {
			return err
		}
	}
	return nil
}
