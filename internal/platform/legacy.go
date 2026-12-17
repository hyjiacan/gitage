package platform

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// LegacyConfig is the parsed legacy KEY = VALUE config file.
type LegacyConfig struct {
	Values map[string]string
}

// ParseLegacyConfig parses the old flat config file (KEY = VALUE lines; # comments).
func ParseLegacyConfig(path string) (*LegacyConfig, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &LegacyConfig{Values: map[string]string{}}, nil
		}
		return nil, err
	}
	defer f.Close()
	lc := &LegacyConfig{Values: map[string]string{}}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		idx := strings.Index(line, "=")
		if idx <= 0 {
			continue
		}
		key := strings.ToUpper(strings.TrimSpace(line[:idx]))
		val := strings.TrimSpace(line[idx+1:])
		if val == "" || strings.ContainsAny(val, " \t") {
			continue
		}
		lc.Values[key] = val
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return lc, nil
}

// LegacyToken is one entry of storage/tokens.json.
type LegacyToken struct {
	ID        string `json:"id"`
	URL       string `json:"url"`
	Username  string `json:"username"`
	Token     string `json:"token"`
	Enabled   bool   `json:"enabled"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

// LegacyTokenFile is the storage/tokens.json wrapper.
type LegacyTokenFile struct {
	Meta struct {
		Version int `json:"version"`
	} `json:"__storage_meta"`
	Data []LegacyToken `json:"data"`
}

// ParseLegacyTokens reads legacy storage/tokens.json (supports both wrapped and raw array files).
func ParseLegacyTokens(path string) ([]LegacyToken, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return nil, nil
	}
	if strings.HasPrefix(trimmed, "[") {
		var arr []LegacyToken
		if err := json.Unmarshal(data, &arr); err != nil {
			return nil, fmt.Errorf("解析旧 tokens.json 失败: %w", err)
		}
		return arr, nil
	}
	var file LegacyTokenFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("解析旧 tokens.json 失败: %w", err)
	}
	return file.Data, nil
}

// InferPlatform guesses a platform from a legacy token's URL.
func InferPlatform(tokenURL string) string {
	u := strings.ToLower(tokenURL)
	switch {
	case strings.Contains(u, "github"):
		return "github"
	case strings.Contains(u, "gitlab"):
		return "gitlab"
	case strings.Contains(u, "gogs"):
		return "gogs"
	default:
		return "gitea"
	}
}
