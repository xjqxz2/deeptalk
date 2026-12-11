package attachment

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

// buildZip 拼一个最小的 OOXML 包，供测试用。
// entries 是「包内路径 → 内容」，必须是合法 XML。
func buildZip(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for name, content := range entries {
		file, err := writer.Create(name)
		if err != nil {
			t.Fatalf("创建 zip 条目失败: %v", err)
		}
		if _, err := file.Write([]byte(content)); err != nil {
			t.Fatalf("写入 zip 条目失败: %v", err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("关闭 zip 失败: %v", err)
	}
	return buffer.Bytes()
}

// TestClassifyOffice 分类：Office 四种优势要认出来，老式二进制要判为不支持。
func TestClassifyOffice(t *testing.T) {
	cases := []struct {
		mime string
		name string
		want docKind
	}{
		{"", "报告.DOCX", docDocx},
		{"", "账目.xlsx", docXlsx},
		{"", "汇报.pptx", docPptx},
		{"application/vnd.openxmlformats-officedocument.wordprocessingml.document", "无扩展名", docDocx},
		{"application/vnd.openxmlformats-officedocument.wordprocessingml.document; charset=binary", "x", docDocx},
		// 老式二进制格式：明确不支持，交给调用方提示另存
		{"", "旧文档.doc", docUnsupported},
		{"", "旧表格.xls", docUnsupported},
		{"", "旧幻灯片.ppt", docUnsupported},
		// 原有类型不受影响
		{"application/pdf", "a.pdf", docPDF},
		{"text/plain", "a.txt", docPlain},
	}
	for _, item := range cases {
		if got := classify(item.mime, item.name); got != item.want {
			t.Errorf("classify(%q, %q) = %v, want %v", item.mime, item.name, got, item.want)
		}
	}
}

// TestExtractDocx Word 正文：按段落取文字，<w:t> 拼接成行。
func TestExtractDocx(t *testing.T) {
	data := buildZip(t, map[string]string{
		"word/document.xml": `<?xml version="1.0"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:body>
    <w:p><w:r><w:t>第一段内容</w:t></w:r></w:p>
    <w:p><w:r><w:t>第二段</w:t></w:r><w:r><w:t>拼在一起</w:t></w:r></w:p>
  </w:body>
</w:document>`,
	})
	text, err := extractText(docDocx, data, "a.docx")
	if err != nil {
		t.Fatalf("抽取失败: %v", err)
	}
	if !strings.Contains(text, "第一段内容") {
		t.Errorf("缺少第一段: %q", text)
	}
	if !strings.Contains(text, "第二段拼在一起") {
		t.Errorf("同一段落内的多个 run 应当拼起来: %q", text)
	}
}

// TestExtractXlsx 表格正文：共享字符串要按下标还原，行结构要保留。
func TestExtractXlsx(t *testing.T) {
	data := buildZip(t, map[string]string{
		"xl/sharedStrings.xml": `<?xml version="1.0"?>
<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <si><t>科目</t></si>
  <si><t>金额</t></si>
  <si><t>餐饮</t></si>
</sst>`,
		"xl/worksheets/sheet1.xml": `<?xml version="1.0"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <sheetData>
    <row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c></row>
    <row r="2"><c r="A2" t="s"><v>2</v></c><c r="B2"><v>128</v></c></row>
  </sheetData>
</worksheet>`,
	})
	text, err := extractText(docXlsx, data, "a.xlsx")
	if err != nil {
		t.Fatalf("抽取失败: %v", err)
	}
	// 共享字符串必须还原成真实文字，而不是留下下标 0/1
	if !strings.Contains(text, "科目") || !strings.Contains(text, "金额") {
		t.Errorf("共享字符串没还原: %q", text)
	}
	// 数字单元格原样保留
	if !strings.Contains(text, "128") {
		t.Errorf("数字单元格丢失: %q", text)
	}
	// 同一行应保持在一行内（用制表符分隔）
	if !strings.Contains(text, "餐饮\t128") {
		t.Errorf("行结构没保留: %q", text)
	}
}

// TestExtractPptxOrder 幻灯片必须按数字顺序读。
// 按字符串排序会得到 slide1、slide10、slide2，读起来是乱的。
func TestExtractPptxOrder(t *testing.T) {
	makeSlide := func(text string) string {
		return `<?xml version="1.0"?>
<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"
       xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main">
  <p:cSld><p:spTree><p:sp><p:txBody>
    <a:p><a:r><a:t>` + text + `</a:t></a:r></a:p>
  </p:txBody></p:sp></p:spTree></p:cSld>
</p:sld>`
	}
	data := buildZip(t, map[string]string{
		"ppt/slides/slide1.xml":  makeSlide("第一页"),
		"ppt/slides/slide2.xml":  makeSlide("第二页"),
		"ppt/slides/slide10.xml": makeSlide("第十页"),
	})
	text, err := extractText(docPptx, data, "a.pptx")
	if err != nil {
		t.Fatalf("抽取失败: %v", err)
	}
	first := strings.Index(text, "第一页")
	second := strings.Index(text, "第二页")
	tenth := strings.Index(text, "第十页")
	if first < 0 || second < 0 || tenth < 0 {
		t.Fatalf("有页面没读到: %q", text)
	}
	if !(first < second && second < tenth) {
		t.Errorf("页序错误，应当 1 < 2 < 10: %q", text)
	}
}

// TestOfficeRejectsBroken 坏文件要报错而不是返回空串，
// 这样调用方才能区分「文件坏了」和「文件里本来就没字」。
func TestOfficeRejectsBroken(t *testing.T) {
	// 不是 zip
	if _, err := extractText(docDocx, []byte("not a zip"), "a.docx"); err == nil {
		t.Error("非 zip 文件应当报错")
	}
	// 是 zip 但缺正文
	empty := buildZip(t, map[string]string{"foo.xml": "<a></a>"})
	if _, err := extractText(docDocx, empty, "a.docx"); err == nil {
		t.Error("缺少 word/document.xml 应当报错")
	}
}
