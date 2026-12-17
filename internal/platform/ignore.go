package platform

import (
	"fmt"
	"path"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

type ignorePattern struct {
	pattern  string
	segments bool // match any path segment (slash-less, non-anchored patterns)
}

// IgnoreMatcher matches relative slash paths against ignore glob patterns.
type IgnoreMatcher struct {
	patterns []ignorePattern
}

// NewIgnoreMatcher validates and compiles ignore patterns (slash-normalized doublestar globs).
func NewIgnoreMatcher(patterns []string) (*IgnoreMatcher, error) {
	m := &IgnoreMatcher{}
	for _, raw := range patterns {
		p := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
		anchored := strings.HasPrefix(p, "/")
		p = strings.TrimPrefix(p, "./")
		p = strings.TrimPrefix(p, "/")
		p = strings.TrimSuffix(p, "/")
		if p == "" || p == "." {
			continue
		}
		if _, err := doublestar.Match(p, "probe"); err != nil {
			return nil, fmt.Errorf("invalid ignore pattern %q: %w", raw, err)
		}
		m.patterns = append(m.patterns, ignorePattern{pattern: p, segments: !anchored && !strings.Contains(p, "/")})
	}
	return m, nil
}

// Match reports whether rel (slash-separated, relative to branch root) is ignored.
func (m *IgnoreMatcher) Match(rel string, isDir bool) bool {
	if m == nil || len(m.patterns) == 0 {
		return false
	}
	rel = strings.TrimPrefix(path.Clean("/"+rel), "/")
	segments := strings.Split(rel, "/")
	for _, ip := range m.patterns {
		if ok, _ := doublestar.Match(ip.pattern, rel); ok {
			return true
		}
		if ip.segments {
			for _, seg := range segments {
				if ok, _ := doublestar.Match(ip.pattern, seg); ok {
					return true
				}
			}
		}
	}
	return false
}
