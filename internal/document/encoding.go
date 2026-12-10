package document

import (
	"bytes"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui/editor"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/encoding/unicode"
)

const (
	utf8BOM    = "\xef\xbb\xbf"
	utf16LEBOM = "\xff\xfe"
	utf16BEBOM = "\xfe\xff"
)

// EncodingInfo 描述编码注册表中的一个编码项，按名称字母序排列供选择器使用。
type EncodingInfo struct {
	ID          string
	Description string
	Aliases     []string
	BOM         bool
	enc         encoding.Encoding
}

// Matches 判断查询词是否匹配该编码的 ID、描述或常见别名。
func (e EncodingInfo) Matches(query string) bool {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return true
	}
	if strings.Contains(strings.ToLower(e.ID), query) ||
		strings.Contains(strings.ToLower(e.Description), query) {
		return true
	}
	for _, alias := range e.Aliases {
		if strings.Contains(strings.ToLower(alias), query) {
			return true
		}
	}
	return false
}

var encodingRegistry = []EncodingInfo{
	{ID: "Big5", Description: "Traditional Chinese", Aliases: []string{"big5-hkscs", "cn-big5", "xx-big5"}, enc: traditionalchinese.Big5},
	{ID: "EUC-JP", Description: "Japanese", Aliases: []string{"eucjp"}, enc: japanese.EUCJP},
	{ID: "EUC-KR", Description: "Korean", Aliases: []string{"euckr", "ks_c_5601-1987", "cp949"}, enc: korean.EUCKR},
	{ID: "GB18030", Description: "Chinese", Aliases: []string{"gb2312", "chinese"}, enc: simplifiedchinese.GB18030},
	{ID: "GBK", Description: "Chinese", Aliases: []string{"cp936", "ms936", "windows-936"}, enc: simplifiedchinese.GBK},
	{ID: "ISO-8859-1", Description: "Western", Aliases: []string{"latin1", "iso8859-1", "cp819"}, enc: charmap.ISO8859_1},
	{ID: "ISO-8859-2", Description: "Central European", Aliases: []string{"latin2", "iso8859-2"}, enc: charmap.ISO8859_2},
	{ID: "ISO-8859-15", Description: "Western", Aliases: []string{"latin9", "iso8859-15"}, enc: charmap.ISO8859_15},
	{ID: "KOI8-R", Description: "Cyrillic", Aliases: []string{"koi8r"}, enc: charmap.KOI8R},
	{ID: "Shift-JIS", Description: "Japanese", Aliases: []string{"shift_jis", "sjis", "ms_kanji", "cp932"}, enc: japanese.ShiftJIS},
	{ID: "UTF-16 BE", Description: "Unicode", Aliases: []string{"utf-16be", "utf16be"}, enc: unicode.UTF16(unicode.BigEndian, unicode.IgnoreBOM)},
	{ID: "UTF-16 LE", Description: "Unicode", Aliases: []string{"utf-16le", "utf16le", "utf-16"}, enc: unicode.UTF16(unicode.LittleEndian, unicode.IgnoreBOM)},
	{ID: "UTF-8", Description: "Unicode", Aliases: []string{"utf8"}},
	{ID: "UTF-8 BOM", Description: "Unicode", Aliases: []string{"utf8-bom", "utf-8 with bom"}, BOM: true},
	{ID: "Windows-1250", Description: "Central European", Aliases: []string{"cp1250"}, enc: charmap.Windows1250},
	{ID: "Windows-1251", Description: "Cyrillic", Aliases: []string{"cp1251"}, enc: charmap.Windows1251},
	{ID: "Windows-1252", Description: "Western", Aliases: []string{"cp1252", "ansi"}, enc: charmap.Windows1252},
}

// Encodings 返回按字母序排列的只读编码注册表，调用方不得修改。
func Encodings() []EncodingInfo {
	return encodingRegistry
}

// FindEncoding 按 ID 或别名查找编码。
func FindEncoding(name string) (EncodingInfo, bool) {
	name = strings.TrimSpace(name)
	for _, info := range encodingRegistry {
		if strings.EqualFold(info.ID, name) {
			return info, true
		}
		for _, alias := range info.Aliases {
			if strings.EqualFold(alias, name) {
				return info, true
			}
		}
	}
	return EncodingInfo{}, false
}

// EncodingLabel 返回状态栏和选择器中显示的编码名称。
func EncodingLabel(doc *Document) string {
	if doc == nil {
		return "UTF-8"
	}
	if doc.Encoding == "UTF-8" && doc.BOM {
		return "UTF-8 BOM"
	}
	return doc.Encoding
}

// LineEndingLabel 返回缓冲区的行尾摘要及是否为 Mixed。
func LineEndingLabel(buf *editor.Buffer) (label string, isMixed bool) {
	if buf == nil {
		return "LF", false
	}
	if buf.MixedLineEndings() {
		return "Mixed", true
	}
	switch buf.LineEnding() {
	case "\r\n":
		return "CRLF", false
	case "\r":
		return "CR", false
	default:
		return "LF", false
	}
}

// decodeDocument 自动检测 BOM、UTF-8 或 UTF-16；其余非 UTF-8 字节按
// ISO-8859-1 逐字节映射，保证未修改字节在普通保存时可原样写回。
func decodeDocument(data []byte) (text, encodingID string, hasBOM bool) {
	switch {
	case bytes.HasPrefix(data, []byte(utf8BOM)):
		encodingID = "UTF-8"
	case bytes.HasPrefix(data, []byte(utf16LEBOM)):
		encodingID = "UTF-16 LE"
	case bytes.HasPrefix(data, []byte(utf16BEBOM)):
		encodingID = "UTF-16 BE"
	default:
		// 合法的 UTF-8 字节也可能符合无 BOM UTF-16 的交错 NUL 模式。
		isValidUTF8 := utf8.Valid(data)
		encodingID = detectUTF16NoBOM(data, isValidUTF8)
		if encodingID == "" && isValidUTF8 {
			return string(data), "UTF-8", false
		}
	}
	if info, ok := FindEncoding(encodingID); ok {
		if decoded, hasBOM, err := decodeWith(info, data); err == nil {
			return decoded, info.ID, hasBOM
		}
	}
	// ISO-8859-1 能解码任意字节。
	decoded, _ := charmap.ISO8859_1.NewDecoder().Bytes(data)
	return string(decoded), "ISO-8859-1", false
}

// detectUTF16NoBOM 用奇偶位 NUL 字节比例检测无 BOM 的 UTF-16 文本。
func detectUTF16NoBOM(data []byte, isValidUTF8 bool) string {
	if len(data) < 4 || len(data)%2 != 0 {
		return ""
	}
	sample := data
	if len(sample) > 4096 {
		sample = sample[:4096]
	}
	pairs := len(sample) / 2
	evenZero, oddZero := 0, 0
	for i := 0; i < len(sample); i += 2 {
		if sample[i] == 0 {
			evenZero++
		}
		if sample[i+1] == 0 {
			oddZero++
		}
	}
	minimumZeros := (pairs + 1) / 2
	if isValidUTF8 {
		// 单个 NUL 无法证明字节交错，继续按 UTF-8 读取。
		minimumZeros = max(2, minimumZeros)
	}
	if oddZero >= minimumZeros && evenZero == 0 {
		return "UTF-16 LE"
	}
	if evenZero >= minimumZeros && oddZero == 0 {
		return "UTF-16 BE"
	}
	return ""
}

// decodeWith 按指定编码解码，只消费一个匹配的 BOM，并报告它是否存在。
func decodeWith(info EncodingInfo, data []byte) (string, bool, error) {
	var hasBOM bool
	switch info.ID {
	case "UTF-8", "UTF-8 BOM":
		data, hasBOM = bytes.CutPrefix(data, []byte(utf8BOM))
		return string(data), hasBOM, nil
	case "UTF-16 LE":
		data, hasBOM = bytes.CutPrefix(data, []byte(utf16LEBOM))
	case "UTF-16 BE":
		data, hasBOM = bytes.CutPrefix(data, []byte(utf16BEBOM))
	}
	decoded, err := info.enc.NewDecoder().Bytes(data)
	if err != nil {
		return "", false, fmt.Errorf("document: decode as %s: %w", info.ID, err)
	}
	return string(decoded), hasBOM, nil
}

// encodingPreset 将选择器项转换为文档保存时使用的编码名和 BOM。
func (e EncodingInfo) encodingPreset() (string, bool) {
	if e.ID == "UTF-8 BOM" {
		return "UTF-8", true
	}
	return e.ID, e.BOM
}

// encodeText 将保留了逐行行尾的 UTF-8 文本编码为写盘字节。
func encodeText(text []byte, encodingID string, hasBOM bool) ([]byte, error) {
	info, ok := FindEncoding(encodingID)
	if !ok {
		return nil, fmt.Errorf("document: unsupported encoding %q", encodingID)
	}
	switch info.ID {
	case "UTF-8", "UTF-8 BOM":
		if hasBOM || info.BOM {
			return append([]byte(utf8BOM), text...), nil
		}
		return text, nil
	default:
		encoded, err := info.enc.NewEncoder().Bytes(text)
		if err != nil {
			return nil, fmt.Errorf("document: encode as %s: %w", info.ID, err)
		}
		if hasBOM {
			switch info.ID {
			case "UTF-16 LE":
				return append([]byte(utf16LEBOM), encoded...), nil
			case "UTF-16 BE":
				return append([]byte(utf16BEBOM), encoded...), nil
			}
		}
		return encoded, nil
	}
}

// DecodeDiskBytes 按当前文档的编码读取磁盘正文，并报告是否含有 BOM。
func DecodeDiskBytes(encodingID string, data []byte) (string, bool, error) {
	info, ok := FindEncoding(encodingID)
	if !ok {
		return "", false, fmt.Errorf("document: unsupported encoding %q", encodingID)
	}
	return decodeWith(info, data)
}
