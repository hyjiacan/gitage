package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gitage/internal/model"
	"gitage/internal/platform"
	"gitage/internal/store"
)

type migrateReport struct {
	DryRun           bool              `json:"dryRun"`
	LegacyRoot       string            `json:"legacyRoot"`
	ConfigMapping    map[string]string `json:"configMapping"`
	ConfigWarnings   []string          `json:"configWarnings"`
	TokensImported   []string          `json:"tokensImported"`
	TokensSkipped    []string          `json:"tokensSkipped"`
	CredentialDrafts []string          `json:"credentialDrafts,omitempty"`
	GitBasicDraft    string            `json:"gitBasicDraft,omitempty"`
	Projects         projectsReport    `json:"projects"`
	Notes            []string          `json:"notes"`
}

type projectsReport struct {
	Scanned        bool     `json:"scanned"`
	Owners         int      `json:"owners"`
	Repos          int      `json:"repos"`
	Branches       int      `json:"branches"`
	Anomalies      []string `json:"anomalies"`
	SampleBranches []string `json:"sampleBranches,omitempty"`
}

func runMigrate(args []string) int {
	fset := flag.NewFlagSet("migrate", flag.ContinueOnError)
	cfgPath := configPathFromFlags(fset)
	legacyRoot := fset.String("legacy-root", "", "legacy Gitage installation directory")
	dryRun := fset.Bool("dry-run", false, "do not write to database")
	importGitBasic := fset.Bool("import-git-basic", false, "convert legacy GIT_USERNAME/GIT_PASSWORD into an encrypted basic credential")
	platformOverride := fset.String("platform", "", "force platform for legacy tokens (gitea|gogs|gitlab|github)")
	jsonOut := fset.Bool("json", false, "output JSON report")
	if err := fset.Parse(args); err != nil {
		return 2
	}
	if *legacyRoot == "" {
		fmt.Fprintln(os.Stderr, "必须指定 --legacy-root")
		return 2
	}
	cfg, err := platform.LoadConfig(*cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "配置错误:", err)
		return 1
	}
	report := migrateReport{
		DryRun:         *dryRun,
		LegacyRoot:     *legacyRoot,
		ConfigMapping:  map[string]string{},
		ConfigWarnings: []string{},
		TokensImported: []string{},
		TokensSkipped:  []string{},
		Notes:          []string{"旧 .cache/ 目录被忽略（不迁移）", "运行期不会读取旧 config 文件"},
	}

	// 1. Legacy config mapping.
	lc, err := platform.ParseLegacyConfig(filepath.Join(*legacyRoot, "config"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "读取旧配置失败:", err)
		return 1
	}
	mapKey := func(oldKey, newKey string) {
		if v, ok := lc.Values[oldKey]; ok {
			report.ConfigMapping[newKey] = v
		}
	}
	mapKey("HOST", "server.host")
	mapKey("PORT", "server.port")
	mapKey("PROJECT_ROOT_PATH", "paths.project_root")
	mapKey("PROJECT_CHECKOUT_PATH", "paths.checkout_root")
	mapKey("LOG_PATH", "paths.log_dir")
	mapKey("LOG_LEVEL", "log.level")
	mapKey("KK_FILE_VIEW", "preview.kkfileview_url")
	if v, ok := lc.Values["ENABLE_FILE_INFO"]; ok {
		if strings.EqualFold(v, "true") || v == "1" {
			report.ConfigMapping["file_info.mode"] = "lazy"
		} else {
			report.ConfigMapping["file_info.mode"] = "off"
		}
	}
	if _, ok := lc.Values["PROJECT_ROOT_URL"]; ok {
		report.ConfigWarnings = append(report.ConfigWarnings, "PROJECT_ROOT_URL 为旧死配置，已丢弃")
	}
	gitUser, hasGitUser := lc.Values["GIT_USERNAME"]
	_, hasGitPass := lc.Values["GIT_PASSWORD"]
	if hasGitUser || hasGitPass {
		report.ConfigWarnings = append(report.ConfigWarnings, "GIT_USERNAME/GIT_PASSWORD 不会被写入新配置")
		if *importGitBasic {
			report.GitBasicDraft = "basic credential draft: username=" + gitUser + " secret=*** (需要显式在管理页重新录入确认)"
		}
	}

	var st *store.Store
	var box *platform.SecretBox
	if !*dryRun {
		if err := cfg.EnsureDirs(); err != nil {
			fmt.Fprintln(os.Stderr, "初始化目录失败:", err)
			return 1
		}
		st, err = store.Open(cfg.Database.Path)
		if err != nil {
			fmt.Fprintln(os.Stderr, "打开数据库失败:", err)
			return 1
		}
		defer st.Close()
		box, _ = platform.NewSecretBox(cfg.Security.MasterKey)
	} else {
		box, _ = platform.NewSecretBox(cfg.Security.MasterKey)
	}

	// 2. Legacy tokens import.
	tokens, err := platform.ParseLegacyTokens(filepath.Join(*legacyRoot, "storage", "tokens.json"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "读取旧 tokens.json 失败:", err)
		return 1
	}
	existing := map[string]bool{}
	if st != nil {
		if views, err := st.ListCredentials(""); err == nil {
			for _, v := range views {
				existing[v.Platform+"|"+strings.TrimRight(v.BaseURL, "/")+"|"+v.Name] = true
			}
		}
	}
	for i, tok := range tokens {
		if tok.Token == "" || tok.URL == "" {
			report.TokensSkipped = append(report.TokensSkipped, fmt.Sprintf("#%d: 缺少 url 或 token，跳过", i+1))
			continue
		}
		u, err := url.Parse(tok.URL)
		if err != nil || u.Host == "" {
			report.TokensSkipped = append(report.TokensSkipped, fmt.Sprintf("#%d: url 无法解析，跳过", i+1))
			continue
		}
		baseURL := u.Scheme + "://" + u.Host
		plat := platform.InferPlatform(tok.URL)
		if *platformOverride != "" {
			if !model.ValidPlatform(*platformOverride) {
				fmt.Fprintln(os.Stderr, "--platform 非法")
				return 2
			}
			plat = *platformOverride
		}
		username := tok.Username
		if username == "" {
			username = "legacy"
		}
		name := "legacy-" + username + "@" + u.Host
		key := plat + "|" + baseURL + "|" + name
		masked, last4 := platform.MaskSecret(tok.Token)
		_ = masked
		if *dryRun {
			report.CredentialDrafts = append(report.CredentialDrafts, fmt.Sprintf("%s %s %s (token 尾号 %s)", plat, baseURL, name, last4))
			continue
		}
		if existing[key] {
			report.TokensSkipped = append(report.TokensSkipped, fmt.Sprintf("%s %s (%s): 已存在，跳过", plat, baseURL, name))
			continue
		}
		if !box.Enabled() {
			fmt.Fprintln(os.Stderr, "导入旧 tokens 需要配置主密钥（security.master_key）")
			return 1
		}
		id := platform.NewID("cred")
		enc, err := box.Encrypt(tok.Token, id, "secret")
		if err != nil {
			fmt.Fprintln(os.Stderr, "加密旧 token 失败:", err)
			return 1
		}
		c := &model.PlatformCredential{
			ID:        id,
			Platform:  plat,
			BaseURL:   baseURL,
			AuthType:  model.AuthToken,
			Username:  tok.Username,
			SecretEnc: enc,
			Name:      name,
		}
		if err := st.CreateCredential(c); err != nil {
			report.TokensSkipped = append(report.TokensSkipped, fmt.Sprintf("%s %s (%s): 写入失败 %v", plat, baseURL, name, err))
			continue
		}
		existing[key] = true
		report.TokensImported = append(report.TokensImported, fmt.Sprintf("%s %s (%s) token 尾号 %s", plat, baseURL, name, last4))
		_ = st.AppendAudit(&model.AuditLog{ActorUsername: "system", Action: "migrate.token", Target: id, Result: "success", Detail: plat + " " + baseURL + " " + name})
	}
	if st != nil && len(report.TokensImported) > 0 {
		report.Notes = append(report.Notes, "迁移完成后请清理旧的 storage/tokens.json 明文文件")
	}

	// 3. Validate projects directory.
	projRoot := filepath.Join(*legacyRoot, "projects")
	if _, err := os.Stat(projRoot); err == nil {
		report.Projects = validateLegacyProjects(projRoot)
	} else {
		report.Projects.Scanned = false
		report.Projects.Anomalies = []string{}
	}

	// Output.
	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(report)
	} else {
		printMigrateReport(report)
	}
	return 0
}

func validateLegacyProjects(root string) projectsReport {
	rep := projectsReport{Scanned: true, Anomalies: []string{}}
	owners, err := os.ReadDir(root)
	if err != nil {
		rep.Anomalies = append(rep.Anomalies, "无法读取 projects: "+err.Error())
		return rep
	}
	reposSeen := map[string]bool{}
	for _, oe := range owners {
		if !oe.IsDir() {
			continue
		}
		name := oe.Name()
		if name == "#pending#" || strings.HasPrefix(name, ".") {
			rep.Anomalies = append(rep.Anomalies, "发现内部目录: "+name)
			continue
		}
		rep.Owners++
		repoEntries, err := os.ReadDir(filepath.Join(root, name))
		if err != nil {
			continue
		}
		for _, re := range repoEntries {
			if !re.IsDir() {
				continue
			}
			reposSeen[name+"/"+re.Name()] = true
			branches, err := os.ReadDir(filepath.Join(root, name, re.Name()))
			if err != nil {
				continue
			}
			for _, be := range branches {
				if !be.IsDir() {
					continue
				}
				bname := be.Name()
				if bname == "#pending#" || strings.HasPrefix(bname, ".") {
					rep.Anomalies = append(rep.Anomalies, fmt.Sprintf("内部目录: %s/%s/%s", name, re.Name(), bname))
					continue
				}
				rep.Branches++
				if len(rep.SampleBranches) < 10 {
					rep.SampleBranches = append(rep.SampleBranches, name+"/"+re.Name()+"/"+bname)
				}
				if strings.Contains(bname, "~") {
					rep.Anomalies = append(rep.Anomalies, fmt.Sprintf("多级分支（旧 branchKey 含 ~）: %s/%s/%s（新版本不再支持旧 ~ 编码，请重新部署该分支）", name, re.Name(), bname))
				}
				branchDir := filepath.Join(root, name, re.Name(), bname)
				if platform.DirExists(filepath.Join(branchDir, ".git")) {
					rep.Anomalies = append(rep.Anomalies, fmt.Sprintf("分支目录内嵌 .git: %s/%s/%s", name, re.Name(), bname))
				}
				pushFile := filepath.Join(branchDir, "gitage.push.json")
				if data, err := os.ReadFile(pushFile); err != nil {
					rep.Anomalies = append(rep.Anomalies, fmt.Sprintf("缺少 gitage.push.json: %s/%s/%s", name, re.Name(), bname))
				} else {
					var obj map[string]any
					if json.Unmarshal(data, &obj) != nil {
						rep.Anomalies = append(rep.Anomalies, fmt.Sprintf("gitage.push.json 非法 JSON: %s/%s/%s", name, re.Name(), bname))
					}
				}
				hasConfig := false
				for _, cfgName := range model.BranchConfigFileNames {
					if _, err := os.Stat(filepath.Join(branchDir, cfgName)); err == nil {
						hasConfig = true
						break
					}
				}
				if !hasConfig {
					rep.Anomalies = append(rep.Anomalies, fmt.Sprintf("缺少分支内容配置（%s，将使用默认配置）: %s/%s/%s", strings.Join(model.BranchConfigFileNames, "/"), name, re.Name(), bname))
				}
			}
		}
	}
	rep.Repos = len(reposSeen)
	if rep.Anomalies == nil {
		rep.Anomalies = []string{}
	}
	return rep
}

func printMigrateReport(rep migrateReport) {
	fmt.Println("== Gitage 迁移报告 ==")
	fmt.Println("legacy root:", rep.LegacyRoot, "dry-run:", rep.DryRun)
	fmt.Printf("时间: %s\n", time.Now().UTC().Format(time.RFC3339))
	fmt.Println("\n-- 配置映射（请手动写入新的 config.yaml）--")
	for k, v := range rep.ConfigMapping {
		fmt.Printf("  %s: %s\n", k, v)
	}
	for _, w := range rep.ConfigWarnings {
		fmt.Println("  [warn]", w)
	}
	fmt.Println("\n-- 旧 Token 迁移 --")
	for _, s := range rep.TokensImported {
		fmt.Println("  [imported]", s)
	}
	for _, s := range rep.CredentialDrafts {
		fmt.Println("  [draft]", s)
	}
	for _, s := range rep.TokensSkipped {
		fmt.Println("  [skipped]", s)
	}
	if rep.GitBasicDraft != "" {
		fmt.Println("  [git-basic]", rep.GitBasicDraft)
	}
	fmt.Println("\n-- projects/ 校验 --")
	if !rep.Projects.Scanned {
		fmt.Println("  未发现 projects/ 目录")
	} else {
		fmt.Printf("  owners=%d repos=%d branches=%d\n", rep.Projects.Owners, rep.Projects.Repos, rep.Projects.Branches)
		for _, a := range rep.Projects.Anomalies {
			fmt.Println("  [anomaly]", a)
		}
	}
	fmt.Println("\n-- 说明 --")
	for _, n := range rep.Notes {
		fmt.Println("  -", n)
	}
}
