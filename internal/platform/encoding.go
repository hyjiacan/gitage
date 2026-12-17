package platform

import (
	"bytes"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
)

// DetectedEnc describes the detected encoding of a text file.
type DetectedEnc struct {
	// Name is a charset label suitable for Content-Type (utf-8, utf-16le, utf-16be, gb18030).
	Name string
	BOM  bool
	// UTF8 reports whether the raw bytes are valid UTF-8 (after BOM handling).
	UTF8 bool
}

// DetectEncoding inspects raw bytes: BOM -> strict UTF-8 -> GB18030 fallback.
func DetectEncoding(raw []byte) (name string, hasBOM bool, validUTF8 bool) {
	switch {
	case bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}):
		return "utf-8", true, true
	case bytes.HasPrefix(raw, []byte{0xFF, 0xFE}):
		return "utf-16le", true, false
	case bytes.HasPrefix(raw, []byte{0xFE, 0xFF}):
		return "utf-16be", true, false
	}
	if utf8.Valid(raw) {
		return "utf-8", false, true
	}
	return "gb18030", false, false
}

// DecodeText decodes raw bytes to a UTF-8 string: BOM (UTF-8/UTF-16LE/BE) -> strict UTF-8 -> GB18030.
// It returns the decoded string and detected charset name.
// Text without a BOM that is valid UTF-8 is returned as-is.
func DecodeText(raw []byte) (string, string) {
	name, _, _ := DetectEncoding(raw)
	switch name {
	case "utf-8":
		return string(bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})), "utf-8"
	case "utf-16le":
		dec := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewDecoder()
		out, _, err := transform.Bytes(dec, raw)
		if err != nil {
			return string(raw), "utf-16le"
		}
		return string(out), "utf-16le"
	case "utf-16be":
		dec := unicode.UTF16(unicode.BigEndian, unicode.UseBOM).NewDecoder()
		out, _, err := transform.Bytes(dec, raw)
		if err != nil {
			return string(raw), "utf-16be"
		}
		return string(out), "utf-16be"
	default:
		dec := simplifiedchinese.GB18030.NewDecoder()
		out, _, err := transform.Bytes(dec, raw)
		if err != nil {
			return string(raw), "gb18030"
		}
		return string(out), "gb18030"
	}
}
