package attachment

// Office 文档（docx / xlsx / pptx）的正文抽取。
//
// 为什么不用库：这三种格式都是 **ZIP 包 + XML**，用标准库 archive/zip + encoding/xml
// 就能取到正文。引一个 Office 解析库（unioffice 之类）会带来许可证与体积问题，
// 而我们只要「把文字读出来」这一件事。
//
// 老式二进制格式（.doc/.xls/.ppt）是 OLE2 复合文档，解析成本高得多，
// 这里**不支持**，交给调用方提示用户「另存为 .docx」——比读出一堆乱码诚实。

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
)

// ZIP 解压的安全上限。
//
// 上传的压缩包可以很小但解压后极大（zip bomb），不设上限会直接把内存打爆，
// 所以条目数、单条大小、总大小三者都要卡住。
const (
	maxZipEntries = 2000     // 单个 Office 文件最多的 zip 条目数
	maxZipTotal   = 64 << 20 // 解压后总字节上限（64MB）
	maxZipEntry   = 16 << 20 // 单个条目字节上限（16MB）
)

// officeExt 是支持的 Office 扩展名。
var officeExt = map[string]docKind{
	".docx": docDocx,
	".xlsx": docXlsx,
	".pptx": docPptx,
}

// officeMIME 是 Office 的 MIME 类型（浏览器给的值，部分环境会带参数）。
var officeMIME = map[string]docKind{
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document":   docDocx,
	"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":         docXlsx,
	"application/vnd.openxmlformats-officedocument.presentationml.presentation": docPptx,
}

// legacyOfficeExt 是老式二进制 Office 格式：明确告知不支持，而不是当成未知文件吞掉。
var legacyOfficeExt = map[string]string{
	".doc": ".docx",
	".xls": ".xlsx",
	".ppt": ".pptx",
}

// openOfficeZip 打开 Office 文件并返回条目索引，同时做解压体积的预检。
func openOfficeZip(data []byte) (map[string]*zip.File, error) {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		// 常见原因：文件被截断、或者是加密的 Office 文档（加密后不再是纯 zip）
		return nil, fmt.Errorf("不是有效的 Office 文档（可能已加密或被截断）")
	}
	if len(reader.File) > maxZipEntries {
		return nil, fmt.Errorf("Office 文档内部条目过多（%d），已拒绝解析", len(reader.File))
	}
	files := make(map[string]*zip.File, len(reader.File))
	var total uint64
	for _, file := range reader.File {
		if file.UncompressedSize64 > maxZipEntry {
			return nil, fmt.Errorf("Office 文档内部文件过大，已拒绝解析")
		}
		total += file.UncompressedSize64
		if total > maxZipTotal {
			return nil, fmt.Errorf("Office 文档解压后过大，已拒绝解析")
		}
		files[file.Name] = file
	}
	return files, nil
}

// readZipEntry 读取一个 zip 条目，并再次限制实际读入的字节数。
//
// ValidateSize 只是声明值，解压流的实际长度仍可能超限，所以用 LimitReader 兜底。
func readZipEntry(files map[string]*zip.File, name string) ([]byte, bool) {
	file, ok := files[name]
	if !ok {
		return nil, false
	}
	reader, err := file.Open()
	if err != nil {
		return nil, false
	}
	defer reader.Close()
	buf, err := io.ReadAll(io.LimitReader(reader, maxZipEntry))
	if err != nil {
		return nil, false
	}
	return buf, true
}

// docxText 抽取 Word 正文。
//
// docx 的正文都在 word/document.xml 里：段落是 <w:p>，文字是 <w:t>。
// 按段落换行能保留可读结构；表格与页眉页脚这里不展开（正文优先）。
func docxText(data []byte) (string, error) {
	files, err := openOfficeZip(data)
	if err != nil {
		return "", err
	}
	raw, ok := readZipEntry(files, "word/document.xml")
	if !ok {
		return "", fmt.Errorf("Word 文档缺少正文")
	}

	decoder := xml.NewDecoder(bytes.NewReader(raw))
	var builder strings.Builder
	inText := false
	sawText := false
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			break // XML 损坏时保留已读到的部分，不要整份丢掉
		}
		switch element := token.(type) {
		case xml.StartElement:
			switch element.Name.Local {
			case "t":
				inText = true
				sawText = true
			case "p":
				// 段落开始不做处理，结束才换行
			}
		case xml.CharData:
			if inText {
				builder.Write(element)
			}
		case xml.EndElement:
			switch element.Name.Local {
			case "t":
				inText = false
			case "p":
				builder.WriteString("\n")
			}
		}
	}
	if !sawText {
		return "", fmt.Errorf("Word 文档里没有可读文字")
	}
	return builder.String(), nil
}

// pptxText 抽取幻灯片文字。
//
// 坑：幻灯片文件名是 slide1.xml、slide2.xml……直接按字符串排序会得到
// slide1、slide10、slide2 的顺序，读起来完全是乱的。必须按数字排序。
func pptxText(data []byte) (string, error) {
	files, err := openOfficeZip(data)
	if err != nil {
		return "", err
	}

	type slide struct {
		index int
		name  string
	}
	slides := make([]slide, 0, 16)
	for name := range files {
		if !strings.HasPrefix(name, "ppt/slides/slide") || !strings.HasSuffix(name, ".xml") {
			continue
		}
		number := strings.TrimSuffix(strings.TrimPrefix(name, "ppt/slides/slide"), ".xml")
		index, err := strconv.Atoi(number)
		if err != nil {
			continue
		}
		slides = append(slides, slide{index: index, name: name})
	}
	if len(slides) == 0 {
		return "", fmt.Errorf("PPT 里没有找到幻灯片")
	}
	sort.Slice(slides, func(i, j int) bool { return slides[i].index < slides[j].index })

	var builder strings.Builder
	for _, item := range slides {
		raw, ok := readZipEntry(files, item.name)
		if !ok {
			continue
		}
		builder.WriteString(fmt.Sprintf("第 %d 页\n", item.index))
		decoder := xml.NewDecoder(bytes.NewReader(raw))
		inText := false
		for {
			token, err := decoder.Token()
			if err != nil {
				break
			}
			switch element := token.(type) {
			case xml.StartElement:
				if element.Name.Local == "t" {
					inText = true
				}
			case xml.CharData:
				if inText {
					builder.Write(element)
				}
			case xml.EndElement:
				if element.Name.Local == "t" {
					inText = false
					builder.WriteString("\n")
				}
			}
		}
		builder.WriteString("\n")
	}
	return builder.String(), nil
}

// xlsxText 抽取表格文字。
//
// xlsx 的文字有两处：xl/sharedStrings.xml 存共享字符串（单元格只存下标），
// xl/worksheets/sheetN.xml 存单元格与它们的引用。只读 sheet 不读共享串，会得到一堆数字；
// 只读共享串不读 sheet，会丢掉「哪个值在哪一行」的结构。
func xlsxText(data []byte) (string, error) {
	files, err := openOfficeZip(data)
	if err != nil {
		return "", err
	}
	shared := readSharedStrings(files)

	type sheet struct {
		index int
		name  string
	}
	sheets := make([]sheet, 0, 8)
	for name := range files {
		if !strings.HasPrefix(name, "xl/worksheets/sheet") || !strings.HasSuffix(name, ".xml") {
			continue
		}
		number := strings.TrimSuffix(strings.TrimPrefix(name, "xl/worksheets/sheet"), ".xml")
		index, err := strconv.Atoi(number)
		if err != nil {
			continue
		}
		sheets = append(sheets, sheet{index: index, name: name})
	}
	if len(sheets) == 0 {
		return "", fmt.Errorf("表格里没有找到工作表")
	}
	sort.Slice(sheets, func(i, j int) bool { return sheets[i].index < sheets[j].index })

	var builder strings.Builder
	for _, item := range sheets {
		raw, ok := readZipEntry(files, item.name)
		if !ok {
			continue
		}
		builder.WriteString(fmt.Sprintf("工作表 %d\n", item.index))
		writeSheetRows(&builder, raw, shared)
		builder.WriteString("\n")
	}
	return builder.String(), nil
}

// readSharedStrings 读取共享字符串表，返回「下标 → 文本」。
//
// 单元格里的 t="s" + v 是下标，必须靠这张表还原成真实文字。
func readSharedStrings(files map[string]*zip.File) []string {
	raw, ok := readZipEntry(files, "xl/sharedStrings.xml")
	if !ok {
		return nil
	}
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	out := make([]string, 0, 128)
	var current strings.Builder
	inItem, inText := false, false
	for {
		token, err := decoder.Token()
		if err != nil {
			break
		}
		switch element := token.(type) {
		case xml.StartElement:
			switch element.Name.Local {
			case "si":
				inItem = true
				current.Reset()
			case "t":
				inText = true
			}
		case xml.CharData:
			if inItem && inText {
				current.Write(element)
			}
		case xml.EndElement:
			switch element.Name.Local {
			case "t":
				inText = false
			case "si":
				inItem = false
				out = append(out, current.String())
			}
		}
	}
	return out
}

// writeSheetRows 把一张工作表写成「一行一行、单元格以制表符分隔」的文本。
//
// 保留行结构很重要：财务表如果打平成一段文字，模型无法判断哪个数字属于哪个科目。
func writeSheetRows(builder *strings.Builder, raw []byte, shared []string) {
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	var row strings.Builder
	var cell strings.Builder
	inValue, inInline := false, false
	cellType := ""
	hasCell := false
	flushRow := func() {
		if row.Len() == 0 {
			return
		}
		builder.WriteString(strings.TrimRight(row.String(), "\t"))
		builder.WriteString("\n")
		row.Reset()
	}
	flushCell := func() {
		if !hasCell {
			return
		}
		text := cell.String()
		if cellType == "s" {
			// 共享字符串：值是下标，需要查表还原
			if index, err := strconv.Atoi(strings.TrimSpace(text)); err == nil && index >= 0 && index < len(shared) {
				text = shared[index]
			}
		}
		row.WriteString(strings.TrimSpace(text))
		row.WriteString("\t")
		cell.Reset()
		hasCell = false
		cellType = ""
	}
	for {
		token, err := decoder.Token()
		if err != nil {
			break
		}
		switch element := token.(type) {
		case xml.StartElement:
			switch element.Name.Local {
			case "row":
				row.Reset()
			case "c":
				hasCell = true
				cell.Reset()
				cellType = ""
				for _, attr := range element.Attr {
					if attr.Name.Local == "t" {
						cellType = attr.Value
					}
				}
			case "v":
				inValue = true
			case "is":
				inInline = true
			case "t":
				if inInline {
					inValue = true
				}
			}
		case xml.CharData:
			if inValue {
				cell.Write(element)
			}
		case xml.EndElement:
			switch element.Name.Local {
			case "v", "t":
				inValue = false
			case "is":
				inInline = false
			case "c":
				flushCell()
			case "row":
				flushCell()
				flushRow()
			}
		}
	}
	flushCell()
	flushRow()
}
