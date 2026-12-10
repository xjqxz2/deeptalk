package attachment

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func testService(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	svc, err := NewService(db, t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	return svc, db
}

func pngBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 32, 24))
	for x := 0; x < 32; x++ {
		for y := 0; y < 24; y++ {
			img.Set(x, y, color.RGBA{R: 77, G: 107, B: 254, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSaveLoadAttach(t *testing.T) {
	svc, _ := testService(t)
	asset, err := svc.Save(context.Background(), 7, "../evil\nname.png", pngBytes(t))
	if err != nil {
		t.Fatal(err)
	}
	if asset.Info.Width != 32 || asset.Info.Height != 24 {
		t.Fatalf("unexpected size: %+v", asset.Info)
	}
	if asset.Info.URL == "" || asset.Info.Name == "" {
		t.Fatalf("missing info: %+v", asset.Info)
	}
	loaded, err := svc.Load(context.Background(), 7, []uint{asset.Info.ID})
	if err != nil || len(loaded) != 1 {
		t.Fatalf("load: %v %d", err, len(loaded))
	}
	dataURL, err := loaded[0].DataURL()
	if err != nil || len(dataURL) < 20 {
		t.Fatalf("data url: %v", err)
	}
	if _, err := svc.Load(context.Background(), 8, []uint{asset.Info.ID}); err == nil {
		t.Fatal("other user should not load attachment")
	}
	if err := svc.Attach(context.Background(), 7, 99, []uint{asset.Info.ID}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Open(context.Background(), 8, asset.Info.ID); err == nil {
		t.Fatal("other user should not open attachment")
	}
}

// TestAcceptDocument 文本类文件现在应该被接受并抽出正文（原来一律拒绝）。
// 行为变更的理由：拖文件进对话框要能读内容，见 document.go。
func TestAcceptDocument(t *testing.T) {
	svc, _ := testService(t)
	asset, err := svc.Save(context.Background(), 1, "说明.md", []byte("# 标题\n\n正文内容"))
	if err != nil {
		t.Fatalf("Markdown 应当被接受: %v", err)
	}
	if asset.Text == "" {
		t.Fatal("Markdown 没有抽出正文")
	}
	if !strings.Contains(asset.Text, "正文内容") {
		t.Errorf("正文字段不对: %q", asset.Text)
	}
	if asset.Info.Kind != "document" {
		t.Errorf("kind = %q, 期望 document", asset.Info.Kind)
	}
}

// TestRejectBinary 二进制文件仍然要拒绝：抽不出正文，存下来也没用。
func TestRejectBinary(t *testing.T) {
	svc, _ := testService(t)
	if _, err := svc.Save(context.Background(), 1, "x.bin", []byte{0x00, 0x01, 0x02, 0xFF}); err == nil {
		t.Fatal("二进制文件应当被拒绝")
	}
}
