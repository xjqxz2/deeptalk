package attachment

import (
	"bytes"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ledongthuc/pdf"
)

// 文档正文抽取。
//
// 目标：用户把文件拖进对话框，模型就能「看到」内容，而不是只拿到一个文件名。
// 图片走视觉模型，这里只处理文本类与 PDF。
//
// 抽取结果要落库（attachment.Text），所以必须**有上限**：
// 一份几百页的 PDF 全塞进上下文会把窗口打爆，也会让每轮对话都变慢。

const (
	// MaxTextRunes 是单个文档注入上下文的字符上限（约 12000 字，够一份长报告）。
	MaxTextRunes = 12000
	// MaxDocumentBytes 是允许上传的文档字节上限。
	MaxDocumentBytes = 20 << 20
)

// docKind 描述一个文档按什么方式取正文。
type docKind int

const (
	docUnsupported docKind = iota
	docPlain               // 纯文本：直接按 UTF-8 读
	docPDF                 // PDF：走文本层抽取
	docDocx                // Word（OOXML）：解压读 word/document.xml
	docXlsx                // Excel（OOXML）：读共享字符串 + 工作表
	docPptx                // PowerPoint（OOXML）：逐页读 ppt/slides/slideN.xml
)

// 纯文本类的 MIME（DetectContentType 只认得出很少几种，其余按扩展名判断）。
var plainMIME = map[string]bool{
	"text/plain":             true,
	"text/markdown":          true,
	"text/csv":               true,
	"text/html":              true,
	"application/json":       true,
	"application/xml":        true,
	"application/javascript": true,
	"image/svg+xml":          true,
	"application/x-yaml":     true,
}

// 纯文本类的扩展名（MIME 猜不出来时兜底）。
var plainExt = map[string]bool{
	".md": true, ".markdown": true, ".txt": true, ".log": true, ".csv": true,
	".tsv": true, ".json": true, ".yaml": true, ".yml": true, ".toml": true,
	".ini": true, ".conf": true, ".xml": true, ".html": true, ".htm": true,
	".css": true, ".js": true, ".ts": true, ".vue": true, ".py": true,
	".go": true, ".rs": true, ".java": true, ".kt": true, ".c": true,
	".h": true, ".cpp": true, ".sh": true, ".sql": true, ".svg": true,
	".env": true, ".gitignore": true,
}

// classify 判断一个上传文件能不能读正文，以及怎么读。
// 先看 MIME，再看扩展名：很多编辑器上传 Markdown 时 MIME 是 application/octet-stream。
func classify(mime, name string) docKind {
	lower := strings.ToLower(mime)
	if lower == "application/pdf" {
		return docPDF
	}
	if plainMIME[lower] || strings.HasPrefix(lower, "text/") {
		return docPlain
	}
	// Office 的 MIME 在各浏览器/系统上五花八门，扩展名更可靠，所以先查扩展名再查 MIME
	ext := strings.ToLower(fileExt(name))
	if kind, ok := officeExt[ext]; ok {
		return kind
	}
	if kind, ok := officeMIME[strings.TrimSpace(strings.SplitN(lower, ";", 2)[0])]; ok {
		return kind
	}
	if ext == ".pdf" {
		return docPDF
	}
	if plainExt[ext] {
		return docPlain
	}
	return docUnsupported
}

// fileExt 取小写扩展名（含点）。没有扩展名返回空串。
func fileExt(name string) string {
	index := strings.LastIndex(name, ".")
	if index < 0 {
		return ""
	}
	return name[index:]
}

// extractText 从文件字节里抽正文。
// 抽不出来不算错误：调用方会把文档当成「未能读取」，仍然让模型知道用户传了这个文件。
func extractText(kind docKind, data []byte, name string) (string, error) {
	switch kind {
	case docPlain:
		return clipText(cleanText(decodeText(data))), nil
	case docPDF:
		text, err := pdfText(data)
		if err != nil {
			return "", err
		}
		return clipText(cleanText(text)), nil
	case docDocx:
		text, err := docxText(data)
		if err != nil {
			return "", err
		}
		return clipText(cleanText(text)), nil
	case docXlsx:
		text, err := xlsxText(data)
		if err != nil {
			return "", err
		}
		return clipText(cleanText(text)), nil
	case docPptx:
		text, err := pptxText(data)
		if err != nil {
			return "", err
		}
		return clipText(cleanText(text)), nil
	default:
		return "", nil
	}
}

// pdfText 抽取 PDF 的文本层。
// 扫描件没有文本层，返回空串——这类要靠 OCR，不在当前范围内。
func pdfText(data []byte) (string, error) {
	reader, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", err
	}
	var builder strings.Builder
	for index := 1; index <= reader.NumPage(); index++ {
		page := reader.Page(index)
		if page.V.IsNull() {
			continue
		}
		content, err := page.GetPlainText(nil)
		if err != nil {
			// 单页失败不影响其它页：继续往下读，能拿到多少是多少
			continue
		}
		builder.WriteString(content)
		builder.WriteString("\n")
	}
	return builder.String(), nil
}

// decodeText 把字节转成字符串：优先 UTF-8，非法字节丢弃。
// 国内用户传的 txt 偶尔是 GBK，这里不做完整转码（会引入额外依赖），
// 只保证不产生乱码字节导致 JSON 编码失败。
func decodeText(data []byte) string {
	// 去掉 UTF-8 BOM
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if utf8.Valid(data) {
		return string(data)
	}
	return strings.ToValidUTF8(string(data), "")
}

// cleanText 收敛空白：连续空行压成一个，行尾空格去掉。
// 不这么做的话 PDF 抽出来往往是「一行一个词」，塞进上下文又长又难读。
func cleanText(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	blank := 0
	for _, line := range lines {
		line = strings.TrimRightFunc(line, unicode.IsSpace)
		if strings.TrimSpace(line) == "" {
			blank++
			if blank > 1 {
				continue
			}
			out = append(out, "")
			continue
		}
		blank = 0
		out = append(out, line)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// clipText 按字符截断，并在末尾说明被截断了多少，避免模型以为内容就到这里。
func clipText(text string) string {
	runes := []rune(text)
	if len(runes) <= MaxTextRunes {
		return text
	}
	return string(runes[:MaxTextRunes]) + "\n\n…（内容过长，以上为前 " +
		strconv.Itoa(MaxTextRunes) + " 字）"
}
