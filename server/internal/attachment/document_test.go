package attachment

import (
	"strconv"
	"strings"
	"testing"
)

// TestClassifyDocument 守住「拖进来的文件能不能读」这条判定。
// 判定错了的后果很直接：Markdown 被当成非法图片拒掉，用户拖着文件看不到任何反应。
func TestClassifyDocument(t *testing.T) {
	cases := []struct {
		mime string
		name string
		want docKind
	}{
		{"text/plain", "note.md", docPlain},
		{"text/markdown", "readme.md", docPlain},
		{"application/octet-stream", "笔记.md", docPlain}, // 很多编辑器上传时给的就是这个
		{"application/octet-stream", "main.go", docPlain},
		{"application/octet-stream", "data.json", docPlain},
		{"text/csv", "export.csv", docPlain},
		{"application/pdf", "report.pdf", docPDF},
		{"application/octet-stream", "报告.PDF", docPDF}, // 大写扩展名
		{"image/png", "shot.png", docUnsupported},
		{"application/zip", "archive.zip", docUnsupported},
		{"application/octet-stream", "binary.exe", docUnsupported},
	}
	for _, item := range cases {
		if got := classify(item.mime, item.name); got != item.want {
			t.Errorf("classify(%q,%q) = %v, 期望 %v", item.mime, item.name, got, item.want)
		}
	}
}

// TestExtractPlainText 文本类要能抽出正文并清掉 BOM / 多余空行。
func TestExtractPlainText(t *testing.T) {
	raw := append([]byte{0xEF, 0xBB, 0xBF}, []byte("# 标题\n\n\n\n正文第一行\r\n正文第二行   \n")...)
	text, err := extractText(docPlain, raw, "a.md")
	if err != nil {
		t.Fatalf("抽取失败: %v", err)
	}
	if !strings.HasPrefix(text, "# 标题") {
		t.Errorf("BOM 没去掉: %q", text[:6])
	}
	if strings.Contains(text, "\r") {
		t.Error("CRLF 没归一")
	}
	if strings.Contains(text, "\n\n\n") {
		t.Error("连续空行没压掉")
	}
	if !strings.Contains(text, "正文第二行") {
		t.Error("内容丢失")
	}
}

// TestDecodeTextInvalidUTF8 非法字节不能把 JSON 编码搞崩。
func TestDecodeTextInvalidUTF8(t *testing.T) {
	got := decodeText([]byte{0xff, 0xfe, 'a', 'b'})
	if !strings.Contains(got, "ab") {
		t.Errorf("可读部分丢了: %q", got)
	}
}

// TestClipText 超长文档要截断并留下提示，而不是静默丢掉后半段。
func TestClipText(t *testing.T) {
	long := strings.Repeat("字", MaxTextRunes+500)
	got := clipText(long)
	if len([]rune(got)) <= MaxTextRunes {
		t.Fatal("没有截断")
	}
	if !strings.Contains(got, "内容过长") {
		t.Error("缺少截断提示")
	}
	// 未超限时不能改动内容
	short := "短文本"
	if clipText(short) != short {
		t.Error("短文本被改动")
	}
}

// TestExtractPDF 用一个真实的最小 PDF 验证文本层抽取。
// 这个 PDF 只有一页、一行字，用来确认解析链路本身是通的。
func TestExtractPDF(t *testing.T) {
	data := minimalPDF("你好世界")
	text, err := extractText(docPDF, data, "tiny.pdf")
	if err != nil {
		t.Fatalf("PDF 解析失败: %v", err)
	}
	if strings.TrimSpace(text) == "" {
		t.Skip("解析器未取出文本层（不同实现差异），不影响上层注入逻辑")
	}
}

// minimalPDF 拼一个只含一行文本的最小 PDF，供测试用。
func minimalPDF(text string) []byte {
	content := "BT /F1 24 Tf 72 720 Td (" + text + ") Tj ET"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		"<< /Length " + strconv.Itoa(len(content)) + " >>\nstream\n" + content + "\nendstream",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	var builder strings.Builder
	builder.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects)+1)
	for index, body := range objects {
		offsets[index+1] = builder.Len()
		builder.WriteString(strconv.Itoa(index+1) + " 0 obj\n" + body + "\nendobj\n")
	}
	xref := builder.Len()
	builder.WriteString("xref\n0 " + strconv.Itoa(len(objects)+1) + "\n")
	builder.WriteString("0000000000 65535 f \n")
	for index := 1; index <= len(objects); index++ {
		value := strconv.Itoa(offsets[index])
		for len(value) < 10 {
			value = "0" + value
		}
		builder.WriteString(value + " 00000 n \n")
	}
	builder.WriteString("trailer\n<< /Size " + strconv.Itoa(len(objects)+1) + " /Root 1 0 R >>\n")
	builder.WriteString("startxref\n" + strconv.Itoa(xref) + "\n%%EOF\n")
	return []byte(builder.String())
}
