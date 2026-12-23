package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"gopkg.in/yaml.v3"

	"gitage/internal/model"
	"gitage/internal/platform"
)

// maxBranchConfigSize bounds branch content config files (1 MiB). Larger files
// are rejected and handled like a parse failure (fallback to default config).
const maxBranchConfigSize = 1 << 20

// ParseBranchConfig parses gitage.config.json bytes with legacy-compatible
// defaults. It is kept as the JSON compatibility entry point.
func ParseBranchConfig(raw []byte) (model.BranchConfig, error) {
	return ParseBranchConfigNamed("gitage.config.json", raw)
}

// ParseBranchConfigNamed parses branch content config bytes according to the
// file name extension (.json / .yml / .yaml / .toml). Field types are decoded
// strictly: mismatched types (e.g. a string where bool is expected) return an
// error instead of silently becoming zero values. Unknown fields are ignored,
// consistent with the legacy JSON behavior.
func ParseBranchConfigNamed(name string, raw []byte) (model.BranchConfig, error) {
	if len(raw) > maxBranchConfigSize {
		return model.BranchConfig{}, fmt.Errorf("分支内容配置 %s 超过 %d 字节限制", name, maxBranchConfigSize)
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".json":
		return parseBranchConfigJSON(raw)
	case ".yml", ".yaml":
		return parseBranchConfigYAML(raw)
	case ".toml":
		return parseBranchConfigTOML(raw)
	default:
		return model.BranchConfig{}, fmt.Errorf("不支持的分支内容配置格式: %s", name)
	}
}

func parseBranchConfigJSON(raw []byte) (model.BranchConfig, error) {
	var cfg model.BranchConfig
	if len(strings.TrimSpace(string(raw))) == 0 {
		return cfg, nil
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return model.BranchConfig{}, err
	}
	return cfg, nil
}

func parseBranchConfigYAML(raw []byte) (model.BranchConfig, error) {
	var cfg model.BranchConfig
	if len(strings.TrimSpace(string(raw))) == 0 {
		return cfg, nil
	}
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return model.BranchConfig{}, err
	}
	return cfg, nil
}

func parseBranchConfigTOML(raw []byte) (model.BranchConfig, error) {
	var cfg model.BranchConfig
	if len(strings.TrimSpace(string(raw))) == 0 {
		return cfg, nil
	}
	if err := toml.Unmarshal(raw, &cfg); err != nil {
		return model.BranchConfig{}, err
	}
	return cfg, nil
}

// ReadBranchConfigDir finds and parses the highest-priority branch content
// config file in dir. Candidates are tried in model.BranchConfigFileNames
// order. When a candidate exists but cannot be read or parsed, it is returned
// as the matched name together with a non-nil error (callers fall back to the
// default config and do not try lower-priority candidates).
//
// The returned name is the matched file name ("" when none exists), and found
// reports whether any candidate file exists at all.
func ReadBranchConfigDir(dir string) (cfg model.BranchConfig, name string, found bool, err error) {
	for _, candidate := range model.BranchConfigFileNames {
		p := filepath.Join(dir, candidate)
		st, statErr := os.Stat(p)
		if statErr != nil {
			if os.IsNotExist(statErr) {
				continue
			}
			return model.BranchConfig{}, candidate, true, statErr
		}
		if st.IsDir() {
			return model.BranchConfig{}, candidate, true, fmt.Errorf("%s 不是普通文件", candidate)
		}
		if st.Size() > maxBranchConfigSize {
			return model.BranchConfig{}, candidate, true, fmt.Errorf("%s 超过 %d 字节限制", candidate, maxBranchConfigSize)
		}
		raw, readErr := os.ReadFile(p)
		if readErr != nil {
			return model.BranchConfig{}, candidate, true, readErr
		}
		parsed, parseErr := ParseBranchConfigNamed(candidate, raw)
		if parseErr != nil {
			return model.BranchConfig{}, candidate, true, fmt.Errorf("解析 %s 失败: %w", candidate, parseErr)
		}
		return parsed, candidate, true, nil
	}
	return model.BranchConfig{}, "", false, nil
}

// fetchBranchConfigFromHost fetches the highest-priority branch content config
// at ref via the platform API. Missing files (HTTP 404) are skipped so the next
// candidate can be tried; other errors abort the API attempt.
func fetchBranchConfigFromHost(ctx context.Context, client *platform.HostClient, owner, repo, ref string) (raw []byte, name string, found bool, err error) {
	for _, candidate := range model.BranchConfigFileNames {
		data, ferr := client.GetFile(ctx, owner, repo, ref, candidate)
		if ferr != nil {
			if platform.StatusCode(ferr) == http.StatusNotFound {
				continue
			}
			return nil, "", false, ferr
		}
		return data, candidate, true, nil
	}
	return nil, "", false, nil
}
