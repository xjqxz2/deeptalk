package attachment

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	_ "golang.org/x/image/webp"

	"gorm.io/gorm"
)

// 业务错误。
var (
	ErrNotFound     = errors.New("attachment not found")
	ErrTooLarge     = errors.New("attachment too large")
	ErrUnsupported  = errors.New("unsupported image type")
	ErrInvalidImage = errors.New("invalid image")
	ErrTooMany      = errors.New("too many attachments")
)

// 允许的图片类型与落盘扩展名。
var allowedMIME = map[string]string{
	"image/png":  ".png",
	"image/jpeg": ".jpg",
	"image/gif":  ".gif",
	"image/webp": ".webp",
}

// Service 管理附件元数据与文件。
type Service struct {
	db       *gorm.DB
	dir      string
	maxBytes int64
}

// NewService 创建附件服务，目录不存在时自动创建。
func NewService(db *gorm.DB, dir string, maxBytes int64) (*Service, error) {
	if strings.TrimSpace(dir) == "" {
		dir = "data/uploads"
	}
	if maxBytes <= 0 {
		maxBytes = 8 << 20
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o750); err != nil {
		return nil, err
	}
	return &Service{db: db, dir: abs, maxBytes: maxBytes}, nil
}

// MaxBytes 返回单张图片的字节上限。
func (s *Service) MaxBytes() int64 { return s.maxBytes }

// Save 校验并保存一张图片，返回可展示的元数据。
func (s *Service) Save(ctx context.Context, userID uint, name string, data []byte) (*Asset, error) {
	if int64(len(data)) == 0 {
		return nil, ErrInvalidImage
	}
	if int64(len(data)) > s.maxBytes {
		return nil, ErrTooLarge
	}
	mime := http.DetectContentType(data)
	// 先判断是不是文档（MD / 纯文本 / PDF）：这类不进入图片分支，
	// 否则 DetectContentType 会把 Markdown 认成 text/plain 而被当成非法图片拒绝。
	if kind := classify(mime, name); kind != docUnsupported {
		return s.saveDocument(ctx, userID, name, mime, kind, data)
	}
	ext, ok := allowedMIME[mime]
	if !ok {
		return nil, ErrUnsupported
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	// 过小的图片在部分视觉模型上会被判为无效，也会浪费一次上传
	if err != nil || cfg.Width < 16 || cfg.Height < 16 {
		return nil, ErrInvalidImage
	}
	if !formatAllowed(format) {
		return nil, ErrUnsupported
	}
	storage, err := randomName(ext)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(s.dir, storage)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return nil, err
	}
	row := &Attachment{
		UserID:      userID,
		Name:        safeName(name),
		MIME:        mime,
		Size:        int64(len(data)),
		Width:       cfg.Width,
		Height:      cfg.Height,
		StorageName: storage,
		CreatedAt:   time.Now(),
	}
	if err := dalCreateAttachment(ctx, s.db, row); err != nil {
		_ = os.Remove(path)
		return nil, err
	}
	return &Asset{Info: infoOf(row), Path: path}, nil
}

// saveDocument 保存一份文档并抽取正文。
// 抽取失败不阻断上传：文件照样存下来，前端会显示「未能读取正文」，
// 用户可以把内容粘贴进来——总比直接拒绝上传好。
func (s *Service) saveDocument(ctx context.Context, userID uint, name, mime string, kind docKind, data []byte) (*Asset, error) {
	if int64(len(data)) > MaxDocumentBytes {
		return nil, ErrTooLarge
	}
	ext := fileExt(name)
	if ext == "" {
		if kind == docPDF {
			ext = ".pdf"
		} else {
			ext = ".txt"
		}
	}
	text, _ := extractText(kind, data, name)
	storage, err := randomName(strings.ToLower(ext))
	if err != nil {
		return nil, err
	}
	path := filepath.Join(s.dir, storage)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return nil, err
	}
	row := &Attachment{
		UserID:      userID,
		Name:        safeName(name),
		MIME:        mime,
		Size:        int64(len(data)),
		Text:        text,
		StorageName: storage,
		CreatedAt:   time.Now(),
	}
	if err := dalCreateAttachment(ctx, s.db, row); err != nil {
		_ = os.Remove(path)
		return nil, err
	}
	return &Asset{Info: infoOf(row), Path: path, Text: text}, nil
}

// Load 按 ID 顺序加载当前用户的附件；任意一个不存在都视为非法请求。
func (s *Service) Load(ctx context.Context, userID uint, ids []uint) ([]Asset, error) {
	ids = uniqueIDs(ids)
	if len(ids) == 0 {
		return nil, nil
	}
	if len(ids) > MaxFilesPerMessage {
		return nil, ErrTooMany
	}
	rows, err := dalFindAttachments(ctx, s.db, userID, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[uint]Attachment, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	out := make([]Asset, 0, len(ids))
	for _, id := range ids {
		row, ok := byID[id]
		if !ok {
			return nil, ErrNotFound
		}
		out = append(out, Asset{Info: infoOf(&row), Path: filepath.Join(s.dir, row.StorageName), Text: row.Text})
	}
	return out, nil
}

// Attach 把本次发送的附件关联到用户消息；重复调用是幂等的。
func (s *Service) Attach(ctx context.Context, userID, messageID uint, ids []uint) error {
	ids = uniqueIDs(ids)
	if len(ids) == 0 {
		return nil
	}
	affected, err := dalAttachToMessage(ctx, s.db, userID, messageID, ids)
	if err != nil {
		return err
	}
	if affected != int64(len(ids)) {
		return ErrNotFound
	}
	return nil
}

// Open 返回附件元数据与绝对路径，供 HTTP 层输出图片。
func (s *Service) Open(ctx context.Context, userID, id uint) (*Attachment, string, error) {
	row, err := dalFindAttachment(ctx, s.db, userID, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, "", ErrNotFound
		}
		return nil, "", err
	}
	path := filepath.Join(s.dir, row.StorageName)
	if _, err := os.Stat(path); err != nil {
		return nil, "", ErrNotFound
	}
	return row, path, nil
}

// DataURL 把图片转成 OpenAI 兼容的 data URL，供上游视觉输入使用。
func (a Asset) DataURL() (string, error) {
	data, err := os.ReadFile(a.Path)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("data:%s;base64,%s", a.Info.MIME, base64.StdEncoding.EncodeToString(data)), nil
}

func infoOf(row *Attachment) Info {
	// 图片有宽高且 MIME 是图片（除 svg 外）；其余都当文档。
	// svg 是文本，按文档处理才能抽出内容。
	kind := "document"
	if row.Width > 0 && row.MIME != "image/svg+xml" {
		kind = "image"
	}
	return Info{
		ID:     row.ID,
		Name:   row.Name,
		MIME:   row.MIME,
		Size:   row.Size,
		Width:  row.Width,
		Height: row.Height,
		URL:    fmt.Sprintf("/api/v1/c/attachments/%d", row.ID),
		Kind:   kind,
		Chars:  len([]rune(row.Text)),
	}
}

func uniqueIDs(ids []uint) []uint {
	out := make([]uint, 0, len(ids))
	seen := make(map[uint]struct{}, len(ids))
	for _, id := range ids {
		if id == 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func randomName(ext string) (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw) + ext, nil
}

func safeName(name string) string {
	name = strings.TrimSpace(filepath.Base(strings.ReplaceAll(name, "\\", "/")))
	name = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' || r == 0 {
			return -1
		}
		return r
	}, name)
	if name == "" || name == "." {
		return "image"
	}
	if utf8.RuneCountInString(name) > 120 {
		name = string([]rune(name)[:120])
	}
	return name
}

func formatAllowed(format string) bool {
	switch format {
	case "png", "jpeg", "gif", "webp":
		return true
	default:
		return false
	}
}
