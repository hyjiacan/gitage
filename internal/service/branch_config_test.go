package service

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gitage/internal/model"
)

func TestParseBranchConfigNamedFormats(t *testing.T) {
	rawJSON := `{"type":"markdown","path":"docs","index":"index.md","branch":"master","tag":true,"ignore":["*.tmp","drafts"],"unknownField":{"x":1}}`
	rawYAML := "type: markdown\npath: docs\nindex: index.md\nbranch: master\ntag: true\nignore:\n  - \"*.tmp\"\n  - drafts\nunknownField:\n  x: 1\n"
	rawTOML := "type = \"markdown\"\npath = \"docs\"\nindex = \"index.md\"\nbranch = \"master\"\ntag = true\nignore = [\"*.tmp\", \"drafts\"]\nunknownField = { x = 1 }\n"
	want := model.BranchConfig{
		Type:   "markdown",
		Path:   "docs",
		Index:  "index.md",
		Branch: "master",
		Tag:    true,
		Ignore: []string{"*.tmp", "drafts"},
	}
	cases := []struct {
		name string
		raw  string
	}{
		{"gitage.config.json", rawJSON},
		{"gitage.config.yml", rawYAML},
		{"gitage.config.yaml", rawYAML},
		{"gitage.config.toml", rawTOML},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseBranchConfigNamed(tc.name, []byte(tc.raw))
			if err != nil {
				t.Fatalf("parse %s: %v", tc.name, err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("parse %s = %+v, want %+v", tc.name, got, want)
			}
		})
	}

	// Legacy JSON entry point keeps working.
	got, err := ParseBranchConfig([]byte(rawJSON))
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseBranchConfig = %+v, %v", got, err)
	}

	// Empty/whitespace content yields zero config without error for all formats.
	for _, name := range model.BranchConfigFileNames {
		got, err := ParseBranchConfigNamed(name, []byte(" \n\t "))
		if err != nil || !reflect.DeepEqual(got, model.BranchConfig{}) {
			t.Fatalf("parse empty %s = %+v, %v", name, got, err)
		}
	}
}

func TestParseBranchConfigNamedRejectsBadInput(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"gitage.config.json", `{"tag":"true"}`},
		{"gitage.config.json", `{not json`},
		{"gitage.config.yaml", "tag: \"true\"\n"},
		{"gitage.config.yaml", "tag: \"yes\"\n"},
		{"gitage.config.yaml", "type: true\n"},
		{"gitage.config.yaml", "path: 123\n"},
		{"gitage.config.yaml", "ignore: [1, 2]\n"},
		{"gitage.config.yaml", "ignore: not-a-list\n"},
		{"gitage.config.yaml", "type: [unclosed\n"},
		{"gitage.config.yaml", "- type\n- markdown\n"},
		{"gitage.config.yml", "ignore:\n  - a: b\n"},
		{"gitage.config.toml", "tag = \"true\"\n"},
		{"gitage.config.toml", "ignore = \"*.tmp\"\n"},
		{"gitage.config.toml", "type = [unterminated\n"},
		{"other.txt", "{}"},
	}
	for _, tc := range cases {
		if got, err := ParseBranchConfigNamed(tc.name, []byte(tc.raw)); err == nil {
			t.Errorf("parse %s %q expected error, got %+v", tc.name, tc.raw, got)
		}
	}

	// Oversized content is rejected before parsing.
	big := make([]byte, maxBranchConfigSize+1)
	for i := range big {
		big[i] = ' '
	}
	for _, name := range model.BranchConfigFileNames {
		if _, err := ParseBranchConfigNamed(name, big); err == nil {
			t.Errorf("parse oversized %s expected error", name)
		}
	}
}

func TestReadBranchConfigDirPriorityAndFallback(t *testing.T) {
	dir := t.TempDir()
	if _, name, found, err := ReadBranchConfigDir(dir); found || err != nil || name != "" {
		t.Fatalf("empty dir: name=%q found=%v err=%v", name, found, err)
	}

	writeYAML := "type: yaml\ntag: false\n"
	writeYML := "type: yml\n"
	writeJSON := `{"type":"json"}`
	writeTOML := "type = \"toml\"\n"

	// Add in reverse priority order; the highest-priority existing file must win.
	writeFile(t, filepath.Join(dir, "gitage.config.toml"), writeTOML)
	if cfg, name, found, err := ReadBranchConfigDir(dir); err != nil || !found || name != "gitage.config.toml" || cfg.Type != "toml" {
		t.Fatalf("toml only: cfg=%+v name=%q found=%v err=%v", cfg, name, found, err)
	}
	writeFile(t, filepath.Join(dir, "gitage.config.yaml"), writeYAML)
	if cfg, name, _, err := ReadBranchConfigDir(dir); err != nil || name != "gitage.config.yaml" || cfg.Type != "yaml" {
		t.Fatalf("yaml over toml: cfg=%+v name=%q err=%v", cfg, name, err)
	}
	writeFile(t, filepath.Join(dir, "gitage.config.yml"), writeYML)
	if cfg, name, _, err := ReadBranchConfigDir(dir); err != nil || name != "gitage.config.yml" || cfg.Type != "yml" {
		t.Fatalf("yml over yaml: cfg=%+v name=%q err=%v", cfg, name, err)
	}
	writeFile(t, filepath.Join(dir, "gitage.config.json"), writeJSON)
	if cfg, name, _, err := ReadBranchConfigDir(dir); err != nil || name != "gitage.config.json" || cfg.Type != "json" {
		t.Fatalf("json over yml: cfg=%+v name=%q err=%v", cfg, name, err)
	}

	// Broken highest-priority file reports an error instead of falling through.
	writeFile(t, filepath.Join(dir, "gitage.config.json"), `{"tag":"not-bool"}`)
	if _, name, found, err := ReadBranchConfigDir(dir); !found || name != "gitage.config.json" || err == nil {
		t.Fatalf("broken json should error: name=%q found=%v err=%v", name, found, err)
	}

	// Oversized candidate is rejected as a read error.
	writeFile(t, filepath.Join(dir, "gitage.config.json"), strings.Repeat(" ", maxBranchConfigSize+10))
	if _, name, found, err := ReadBranchConfigDir(dir); !found || name != "gitage.config.json" || err == nil {
		t.Fatalf("oversized json should error: name=%q found=%v err=%v", name, found, err)
	}
}

func TestReadBranchConfigDirRejectsUnsafeCandidates(t *testing.T) {
	// Empty config file is treated as invalid so callers fall back to defaults.
	emptyDir := t.TempDir()
	writeFile(t, filepath.Join(emptyDir, "gitage.config.yaml"), " \n\t ")
	if _, name, found, err := ReadBranchConfigDir(emptyDir); !found || name != "gitage.config.yaml" || err == nil {
		t.Fatalf("empty config should error: name=%q found=%v err=%v", name, found, err)
	}

	// A directory named like a config candidate is rejected.
	dirCandidate := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dirCandidate, "gitage.config.yaml"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, name, found, err := ReadBranchConfigDir(dirCandidate); !found || name != "gitage.config.yaml" || err == nil {
		t.Fatalf("directory config candidate should error: name=%q found=%v err=%v", name, found, err)
	}

	// Symlinked config candidates are rejected instead of being followed.
	symlinkDir := t.TempDir()
	target := filepath.Join(t.TempDir(), "outside.yaml")
	writeFile(t, target, "path: outside\n")
	if err := os.Symlink(target, filepath.Join(symlinkDir, "gitage.config.yaml")); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}
	if _, name, found, err := ReadBranchConfigDir(symlinkDir); !found || name != "gitage.config.yaml" || err == nil || !strings.Contains(err.Error(), "符号链接") {
		t.Fatalf("symlink config candidate should error: name=%q found=%v err=%v", name, found, err)
	}
}

func TestContentLoadBranchNonJSONConfig(t *testing.T) {
	f := setupContentFixture(t)
	root := f.cfg.Paths.ProjectRoot

	// YAML branch.
	ymlDir := filepath.Join(root, "alice", "docs", "yaml-branch")
	writeFile(t, filepath.Join(ymlDir, "gitage.config.yaml"), "type: markdown\npath: guide\nignore:\n  - \"*.tmp\"\n")
	writeFile(t, filepath.Join(ymlDir, "gitage.push.json"), pushJSON("2026-12-18T08:00:00Z", "yaml"))
	writeFile(t, filepath.Join(ymlDir, "guide", "index.md"), "# Guide")
	ov, err := f.content.Overview("alice", "docs", "yaml-branch")
	if err != nil {
		t.Fatalf("overview yaml branch: %v", err)
	}
	if ov.Config.Type != "markdown" || ov.Config.Path != "guide" || ov.PageConfig.Path != "guide" || !reflect.DeepEqual(ov.PageConfig.Ignore, []string{"*.tmp"}) {
		t.Fatalf("yaml config not applied: config=%+v page=%+v", ov.Config, ov.PageConfig)
	}

	// TOML branch.
	tomlDir := filepath.Join(root, "alice", "docs", "toml-branch")
	writeFile(t, filepath.Join(tomlDir, "gitage.config.toml"), "type = \"markdown\"\npath = \"manual\"\ntag = true\n")
	writeFile(t, filepath.Join(tomlDir, "gitage.push.json"), pushJSON("2026-12-18T08:00:00Z", "toml"))
	writeFile(t, filepath.Join(tomlDir, "manual", "index.md"), "# Manual")
	ov, err = f.content.Overview("alice", "docs", "toml-branch")
	if err != nil {
		t.Fatalf("overview toml branch: %v", err)
	}
	if ov.Config.Type != "markdown" || ov.Config.Path != "manual" || !ov.Config.Tag || ov.PageConfig.Path != "manual" {
		t.Fatalf("toml config not applied: config=%+v page=%+v", ov.Config, ov.PageConfig)
	}

	// Invalid non-JSON config falls back to the default template without error.
	badDir := filepath.Join(root, "alice", "docs", "bad-yaml")
	writeFile(t, filepath.Join(badDir, "gitage.config.yaml"), "tag: \"not-a-bool\"\npath: should-not-apply\n")
	writeFile(t, filepath.Join(badDir, "gitage.push.json"), pushJSON("2026-12-18T08:00:00Z", "bad"))
	writeFile(t, filepath.Join(badDir, "docs", "index.md"), "# Default")
	ov, err = f.content.Overview("alice", "docs", "bad-yaml")
	if err != nil {
		t.Fatalf("overview bad config branch: %v", err)
	}
	if ov.Config.Path == "should-not-apply" || ov.PageConfig.Path != "docs" {
		t.Fatalf("invalid config should fall back to default docs: config=%+v page=%+v", ov.Config, ov.PageConfig)
	}
}

func TestDeployReadsNonJSONConfig(t *testing.T) {
	repo := newLocalRepo(t)
	repo.write("gitage.config.yaml", "type: markdown\npath: docs\nignore:\n  - \"*.tmp\"\n")
	repo.write("docs/index.md", "# Home yaml")
	repo.write("docs/skip.tmp", "ignored")
	repo.commit("yaml config")
	repo.push("master")

	env := setupDeployEnv(t, repo, "master", model.FileInfoLazy)
	task := env.addTask("push", "refs/heads/master", "master", "yaml-1")
	env.deploy.RunTaskNow(task.ID)
	done, err := env.st.GetDeployTask(task.ID)
	if err != nil || done == nil || done.Status != model.TaskSuccess {
		t.Fatalf("deploy failed: %+v err=%v", done, err)
	}
	target := filepath.Join(env.cfg.Paths.ProjectRoot, "o", "r", "master")
	if _, err := os.Stat(filepath.Join(target, "docs", "index.md")); err != nil {
		t.Fatalf("content missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, "docs", "skip.tmp")); err == nil {
		t.Fatalf("yaml ignore rule not applied during deploy")
	}
	if _, err := os.Stat(filepath.Join(target, "gitage.config.yaml")); err != nil {
		t.Fatalf("yaml config should be kept in published copy: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, "gitage.config.json")); err == nil {
		t.Fatalf("unexpected json config in published copy")
	}
}

func TestWebhookFetchConfigNonJSON(t *testing.T) {
	env := setupWebhookEnv(t, model.PlatformGitea, "")

	// Platform API: json missing (404) should not abort, yaml is used.
	env.cfgFiles = map[string]string{
		"gitage.config.yaml": "type: markdown\nbranch: master\ntag: true\n",
	}
	cfg := env.wh.fetchConfig(context.Background(), env.binding, model.PlatformGitea, "push", nil, "master", "", "abc")
	if cfg == nil || cfg.Type != "markdown" || !cfg.Tag || cfg.Branch != "master" {
		t.Fatalf("platform yaml config not used: %+v", cfg)
	}

	// Platform API: toml is used when json/yml/yaml all 404.
	env.cfgFiles = map[string]string{
		"gitage.config.toml": "type = \"static\"\nbranch = \"master\"\ntag = false\n",
	}
	cfg = env.wh.fetchConfig(context.Background(), env.binding, model.PlatformGitea, "push", nil, "master", "", "abc")
	if cfg == nil || cfg.Type != "static" || cfg.Tag {
		t.Fatalf("platform toml config not used: %+v", cfg)
	}

	// Fallback: deployed yaml on disk when platform has no candidates.
	env.cfgFiles = map[string]string{}
	writeFile(t, filepath.Join(env.cfg.Paths.ProjectRoot, "o", "r", "master", "gitage.config.yml"), "path: site\ntag: true\n")
	cfg = env.wh.fetchConfig(context.Background(), env.binding, model.PlatformGitea, "push", nil, "master", "", "abc")
	if cfg == nil || cfg.Path != "site" || !cfg.Tag {
		t.Fatalf("deployed yml config not used: %+v", cfg)
	}
}

func TestReadBindingConfigNonJSON(t *testing.T) {
	env := setupWebhookEnv(t, model.PlatformGitea, "")

	// Platform API yaml when no deployed config exists.
	env.cfgFiles = map[string]string{
		"gitage.config.yaml": "type: markdown\npath: site\n",
	}
	res, err := env.ps.ReadBindingConfig(env.actor, env.binding.ID)
	if err != nil {
		t.Fatalf("read binding config (platform yaml): %v", err)
	}
	if res["source"] != "platform" || res["file"] != "gitage.config.yaml" {
		t.Fatalf("platform response wrong: %+v", res)
	}
	if cfg, ok := res["config"].(model.BranchConfig); !ok || cfg.Path != "site" || cfg.Type != "markdown" {
		t.Fatalf("platform config wrong: %+v", res["config"])
	}
	if _, hasErr := res["parseError"]; hasErr {
		t.Fatalf("unexpected parseError: %+v", res)
	}

	// Platform API toml parse error surfaces parseError and keeps file/raw.
	env.cfgFiles = map[string]string{
		"gitage.config.toml": "tag = \"bad\"\n",
	}
	res, err = env.ps.ReadBindingConfig(env.actor, env.binding.ID)
	if err != nil {
		t.Fatalf("read binding config (platform bad toml): %v", err)
	}
	if res["source"] != "platform" || res["file"] != "gitage.config.toml" || res["parseError"] == nil {
		t.Fatalf("parse error response wrong: %+v", res)
	}

	// Deployed disk yml takes priority over platform API.
	writeFile(t, filepath.Join(env.cfg.Paths.ProjectRoot, "o", "r", "master", "gitage.config.yml"), "type: markdown\npath: manual\n")
	env.cfgFiles = map[string]string{
		"gitage.config.yaml": "type: markdown\npath: site\n",
	}
	res, err = env.ps.ReadBindingConfig(env.actor, env.binding.ID)
	if err != nil {
		t.Fatalf("read binding config (deployed yml): %v", err)
	}
	if res["source"] != "deployed" || res["file"] != "gitage.config.yml" {
		t.Fatalf("deployed response wrong: %+v", res)
	}
	if cfg, ok := res["config"].(model.BranchConfig); !ok || cfg.Path != "manual" {
		t.Fatalf("deployed config wrong: %+v", res["config"])
	}
}

func TestWebhookFetchConfigEmptyPlatformFallsBack(t *testing.T) {
	env := setupWebhookEnv(t, model.PlatformGitea, "")
	env.cfgFiles = map[string]string{
		"gitage.config.yaml": "",
	}
	writeFile(t, filepath.Join(env.cfg.Paths.ProjectRoot, "o", "r", "master", "gitage.config.yml"), "path: site\ntag: true\n")
	cfg := env.wh.fetchConfig(context.Background(), env.binding, model.PlatformGitea, "push", nil, "master", "", "abc")
	if cfg == nil || cfg.Path != "site" || !cfg.Tag {
		t.Fatalf("empty platform config should fall back to deployed yml: %+v", cfg)
	}
}

func TestReadBindingConfigInvalidDiskCandidates(t *testing.T) {
	env := setupWebhookEnv(t, model.PlatformGitea, "")
	env.cfgFiles = map[string]string{}
	branchDir := filepath.Join(env.cfg.Paths.ProjectRoot, "o", "r", "master")

	// Empty platform response reports a parse error on the matched candidate.
	env.cfgFiles["gitage.config.yaml"] = ""
	res, err := env.ps.ReadBindingConfig(env.actor, env.binding.ID)
	if err != nil {
		t.Fatalf("read binding config (empty platform): %v", err)
	}
	if res["source"] != "platform" || res["file"] != "gitage.config.yaml" || res["parseError"] == nil {
		t.Fatalf("empty platform response should report parseError: %+v", res)
	}
	env.cfgFiles = map[string]string{}

	// Directory named like a config candidate returns parseError instead of 500.
	if err := os.MkdirAll(filepath.Join(branchDir, "gitage.config.yaml"), 0o755); err != nil {
		t.Fatal(err)
	}
	res, err = env.ps.ReadBindingConfig(env.actor, env.binding.ID)
	if err != nil {
		t.Fatalf("read binding config (dir candidate): %v", err)
	}
	if res["source"] != "deployed" || res["file"] != "gitage.config.yaml" || res["parseError"] == nil {
		t.Fatalf("dir candidate should report parseError: %+v", res)
	}
	if err := os.RemoveAll(filepath.Join(branchDir, "gitage.config.yaml")); err != nil {
		t.Fatal(err)
	}

	// Oversized config is rejected before being read/echoed.
	bigPath := filepath.Join(branchDir, "gitage.config.json")
	writeFile(t, bigPath, strings.Repeat(" ", maxBranchConfigSize+10))
	res, err = env.ps.ReadBindingConfig(env.actor, env.binding.ID)
	if err != nil {
		t.Fatalf("read binding config (oversized): %v", err)
	}
	if res["source"] != "deployed" || res["file"] != "gitage.config.json" || res["parseError"] == nil {
		t.Fatalf("oversized config should report parseError: %+v", res)
	}
	if res["raw"] != "" {
		t.Fatalf("oversized config raw should not be echoed: %d bytes", len(res["raw"].(string)))
	}
}

func TestReservedBranchConfigNamesRejected(t *testing.T) {
	for _, seg := range model.BranchConfigFileNames {
		if _, err := ValidateContentRelPath(seg, false); err == nil {
			t.Errorf("reserved config %s should be rejected", seg)
		}
		if !reservedArtifactNames[seg] {
			t.Errorf("reservedArtifactNames missing %s", seg)
		}
		if relocate, ok := normalizeTemplatePath(seg); ok {
			t.Errorf("normalizeTemplatePath accepted %s -> %q", seg, relocate)
		}
	}
}
