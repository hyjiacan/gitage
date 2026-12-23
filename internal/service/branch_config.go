package service

import (
	"context"
	"encoding/json"
	"errors"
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
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return model.BranchConfig{}, err
	}
	if len(doc.Content) == 0 {
		return cfg, nil
	}
	root := doc.Content[0]
	if root.Kind == yaml.ScalarNode && root.Tag == "!!null" {
		return cfg, nil
	}
	if root.Kind != yaml.MappingNode {
		return model.BranchConfig{}, fmt.Errorf("YAML 配置根节点必须是映射")
	}
	for i := 0; i+1 < len(root.Content); i += 2 {
		keyNode, valueNode := root.Content[i], root.Content[i+1]
		if keyNode.Kind != yaml.ScalarNode || keyNode.Tag != "!!str" {
			return model.BranchConfig{}, fmt.Errorf("YAML 配置键必须为字符串")
		}
		var err error
		switch keyNode.Value {
		case "type":
			cfg.Type, err = yamlStringValue("type", valueNode)
		case "path":
			cfg.Path, err = yamlStringValue("path", valueNode)
		case "index":
			cfg.Index, err = yamlStringValue("index", valueNode)
		case "branch":
			cfg.Branch, err = yamlStringValue("branch", valueNode)
		case "tag":
			cfg.Tag, err = yamlBoolValue("tag", valueNode)
		case "ignore":
			cfg.Ignore, err = yamlStringListValue("ignore", valueNode)
		default:
			// Unknown fields are ignored, consistent with JSON behavior.
		}
		if err != nil {
			return model.BranchConfig{}, err
		}
	}
	return cfg, nil
}

func yamlStringValue(field string, node *yaml.Node) (string, error) {
	if node.Kind != yaml.ScalarNode {
		return "", fmt.Errorf("YAML 字段 %s 必须为字符串", field)
	}
	if node.Tag == "!!null" {
		return "", nil
	}
	if node.Tag != "!!str" {
		return "", fmt.Errorf("YAML 字段 %s 必须为字符串，实际为 %s", field, node.Tag)
	}
	return node.Value, nil
}

func yamlBoolValue(field string, node *yaml.Node) (bool, error) {
	if node.Kind != yaml.ScalarNode || node.Tag != "!!bool" {
		return false, fmt.Errorf("YAML 字段 %s 必须为布尔值", field)
	}
	var b bool
	if err := node.Decode(&b); err != nil {
		return false, fmt.Errorf("YAML 字段 %s 必须为布尔值: %w", field, err)
	}
	return b, nil
}

func yamlStringListValue(field string, node *yaml.Node) ([]string, error) {
	if node.Kind == yaml.ScalarNode && node.Tag == "!!null" {
		return nil, nil
	}
	if node.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("YAML 字段 %s 必须为字符串数组", field)
	}
	list := make([]string, 0, len(node.Content))
	for _, item := range node.Content {
		if item.Kind != yaml.ScalarNode || item.Tag != "!!str" {
			return nil, fmt.Errorf("YAML 字段 %s 的元素必须为字符串", field)
		}
		list = append(list, item.Value)
	}
	return list, nil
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
	raw, name, found, err := readBranchConfigCandidates(dir)
	if err != nil {
		return model.BranchConfig{}, name, found, err
	}
	if !found {
		return model.BranchConfig{}, "", false, nil
	}
	parsed, parseErr := ParseBranchConfigNamed(name, raw)
	if parseErr != nil {
		return model.BranchConfig{}, name, true, fmt.Errorf("解析 %s 失败: %w", name, parseErr)
	}
	return parsed, name, true, nil
}

// readBranchConfigCandidates locates the highest-priority config candidate in
// dir and returns its raw bytes with the same safety checks used everywhere
// (regular file only, symlinks rejected, 1 MiB limit, non-empty content).
func readBranchConfigCandidates(dir string) (raw []byte, name string, found bool, err error) {
	for _, candidate := range model.BranchConfigFileNames {
		data, exists, readErr := readBranchConfigFile(dir, candidate)
		if !exists {
			if readErr != nil {
				return nil, candidate, true, readErr
			}
			continue
		}
		if readErr != nil {
			return nil, candidate, true, readErr
		}
		return data, candidate, true, nil
	}
	return nil, "", false, nil
}

func readBranchConfigFile(dir, candidate string) ([]byte, bool, error) {
	p := filepath.Join(dir, candidate)
	st, err := os.Lstat(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, true, err
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return nil, true, fmt.Errorf("%s 是符号链接，已拒绝", candidate)
	}
	if !st.Mode().IsRegular() {
		return nil, true, fmt.Errorf("%s 不是普通文件", candidate)
	}
	if st.Size() > maxBranchConfigSize {
		return nil, true, fmt.Errorf("%s 超过 %d 字节限制", candidate, maxBranchConfigSize)
	}
	raw, readErr := os.ReadFile(p)
	if readErr != nil {
		return nil, true, readErr
	}
	if len(raw) > maxBranchConfigSize {
		return nil, true, fmt.Errorf("%s 超过 %d 字节限制", candidate, maxBranchConfigSize)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, true, fmt.Errorf("%s 内容为空", candidate)
	}
	return raw, true, nil
}

// fetchBranchConfigFromHost fetches the highest-priority branch content config
// at ref via the platform API. Missing files (HTTP 404) are skipped so the next
// candidate can be tried; other errors abort the API attempt. Empty, oversized
// or content-unavailable responses are reported as matched-candidate errors
// (found=true) so callers can surface/fallback instead of applying zero config.
func fetchBranchConfigFromHost(ctx context.Context, client *platform.HostClient, owner, repo, ref string) (raw []byte, name string, found bool, err error) {
	for _, candidate := range model.BranchConfigFileNames {
		data, ferr := client.GetFileQuiet(ctx, owner, repo, ref, candidate)
		if ferr != nil {
			if platform.StatusCode(ferr) == http.StatusNotFound {
				continue
			}
			if errors.Is(ferr, platform.ErrFileContentUnavailable) {
				return nil, candidate, true, fmt.Errorf("读取 %s 失败: %w", candidate, ferr)
			}
			return nil, "", false, ferr
		}
		if len(data) > maxBranchConfigSize {
			return nil, candidate, true, fmt.Errorf("%s 超过 %d 字节限制", candidate, maxBranchConfigSize)
		}
		if len(strings.TrimSpace(string(data))) == 0 {
			return nil, candidate, true, fmt.Errorf("%s 内容为空", candidate)
		}
		return data, candidate, true, nil
	}
	return nil, "", false, nil
}
