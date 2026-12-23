package model

import (
	"strings"
	"unicode/utf8"
)

const maxPathSegmentInput = 4096

const upperHex = "0123456789ABCDEF"

// EncodePathSegment encodes s as a single RFC 3986 path segment using
// UTF-8 percent-encoding with uppercase hex digits. Only unreserved
// characters (A-Z a-z 0-9 - . _ ~) are kept literal.
func EncodePathSegment(s string) string {
	needs := false
	for i := 0; i < len(s); i++ {
		if !isUnreservedPathByte(s[i]) {
			needs = true
			break
		}
	}
	if !needs {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if isUnreservedPathByte(c) {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(upperHex[c>>4])
		b.WriteByte(upperHex[c&0x0f])
	}
	return b.String()
}

func isUnreservedPathByte(c byte) bool {
	return (c >= 'a' && c <= 'z') ||
		(c >= 'A' && c <= 'Z') ||
		(c >= '0' && c <= '9') ||
		c == '-' || c == '.' || c == '_' || c == '~'
}

func hexNibble(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// DecodePathSegment decodes exactly one layer of RFC 3986 percent-encoding.
// Malformed escapes, invalid UTF-8, NUL and control characters are rejected.
// Literal characters (including '+') are kept as-is; QueryUnescape semantics
// are intentionally not used.
func DecodePathSegment(s string) (string, bool) {
	if len(s) > maxPathSegmentInput {
		return "", false
	}
	if !strings.Contains(s, "%") {
		if !validDecodedText(s) {
			return "", false
		}
		return s, true
	}
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '%' {
			out = append(out, c)
			continue
		}
		if i+2 >= len(s) {
			return "", false
		}
		hi, ok1 := hexNibble(s[i+1])
		lo, ok2 := hexNibble(s[i+2])
		if !ok1 || !ok2 {
			return "", false
		}
		out = append(out, hi<<4|lo)
		i += 2
	}
	if !validDecodedText(string(out)) {
		return "", false
	}
	return string(out), true
}

func validDecodedText(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c == 0x7f {
			return false
		}
	}
	return true
}

// OwnerDirName returns the on-disk directory name for an owner, encoding
// subgroup separators so owner/repo/branchKey keeps a fixed three-level layout.
func OwnerDirName(owner string) string {
	return EncodePathSegment(owner)
}
