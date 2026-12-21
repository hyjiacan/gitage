// Command gitage is the Gitage static site & documentation server.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"gitage/internal/handler"
	"gitage/internal/model"
	"gitage/internal/platform"
	"gitage/internal/service"
	"gitage/internal/store"
	"gitage/web"
)

const Version = "1.0.0-go"

// askpassMode handles git's askpass invocation when GITAGE_ASKPASS=1 is set.
func askpassMode() {
	prompt := strings.Join(os.Args[1:], " ")
	fmt.Println(platform.AskpassAnswer(prompt))
}

func main() {
	if os.Getenv("GITAGE_ASKPASS") == "1" {
		askpassMode()
		return
	}
	args := os.Args[1:]
	if len(args) > 0 {
		switch args[0] {
		case "__askpass":
			prompt := strings.Join(args[1:], " ")
			fmt.Println(platform.AskpassAnswer(prompt))
			return
		case "init-admin":
			os.Exit(runInitAdmin(args[1:]))
		case "migrate":
			os.Exit(runMigrate(args[1:]))
		case "version", "--version", "-v":
			fmt.Println("gitage " + Version)
			return
		case "help", "--help", "-h":
			printUsage()
			return
		}
	}
	os.Exit(runServe(args))
}

func printUsage() {
	fmt.Println(`Usage:
  gitage [--config config.yaml] [--host addr] [--port port]
  gitage init-admin --config config.yaml --username admin --password <pw> [--display-name name] [--email e]
  gitage migrate --legacy-root <dir> --config config.yaml [--dry-run] [--import-git-basic]
  gitage version`)
}

func configPathFromFlags(fs *flag.FlagSet) *string {
	p := fs.String("config", os.Getenv("GITAGE_CONFIG"), "path to config YAML")
	return p
}

type app struct {
	cfg      *platform.Config
	log      *platform.Logger
	store    *store.Store
	auth     *service.AuthService
	platform *service.PlatformService
	box      *platform.SecretBox
	deploy   *service.DeployService
	server   *http.Server
}

func buildApp(cfg *platform.Config, log *platform.Logger) (*app, error) {
	if err := cfg.EnsureDirs(); err != nil {
		return nil, err
	}
	st, err := store.Open(cfg.Database.Path)
	if err != nil {
		return nil, err
	}

	box, err := platform.NewSecretBox(cfg.Security.MasterKey)
	if err != nil {
		st.Close()
		return nil, err
	}
	if !box.Enabled() {
		var encCount int
		_ = st.DB.QueryRow(`SELECT (SELECT COUNT(*) FROM platform_credential WHERE secret_enc <> '') + (SELECT COUNT(*) FROM repository_binding WHERE webhook_secret_enc <> '') + (SELECT COUNT(*) FROM settings WHERE key IN ('auth.oidc.client_secret','auth.oauth2.client_secret','auth.ldap.bind_password') AND value <> '')`).Scan(&encCount)
		if encCount > 0 {
			st.Close()
			return nil, errors.New("存在加密存储的凭据/Webhook Secret/认证密钥，但未配置主密钥（GITAGE_MASTER_KEY 或 security.master_key）；已按 fail-closed 策略拒绝启动")
		}
	}
	// Apply runtime overrides after the secret box exists so encrypted auth secrets can be decrypted.
	service.LoadRuntimeOverridesWithBoxAndLog(st, cfg, box, log)

	askpass, err := platform.DefaultAskpassPath(cfg.Paths.DataDir)
	if err != nil {
		log.Warn("初始化 git askpass 失败", "error", err)
	}
	git := &platform.GitRunner{AskpassPath: askpass}
	cache := store.NewCache(4096)
	locks := service.NewPublishLocks()

	authSvc := service.NewAuthService(st, cfg, box, log)
	platformSvc := service.NewPlatformService(st, cfg, box, log)
	contentSvc := service.NewContentService(st, cfg, log, locks, cache, git)
	deploySvc := service.NewDeployService(st, cfg, box, log, git, contentSvc, platformSvc, locks)
	webhookSvc := service.NewWebhookService(st, platformSvc, cfg, log)
	webhookSvc.Deploy = deploySvc
	webhookSvc.Content = contentSvc
	adminSvc := service.NewAdminService(st, authSvc, cfg, contentSvc, deploySvc, box, log, Version)
	adminSvc.PlatformSvc = platformSvc

	var webFS fs.FS
	if dir := os.Getenv("GITAGE_WEB_DIR"); dir != "" {
		webFS = os.DirFS(dir)
	} else {
		sub, err := fs.Sub(web.DistFS, "dist")
		if err != nil {
			st.Close()
			return nil, fmt.Errorf("加载嵌入前端资源失败: %w", err)
		}
		webFS = sub
	}
	h := handler.New(cfg, st, authSvc, platformSvc, contentSvc, deploySvc, adminSvc, webhookSvc, log, webFS, Version)
	router := h.Router()
	addr := net.JoinHostPort(cfg.Server.Host, fmt.Sprintf("%d", cfg.Server.Port))
	srv := &http.Server{
		Addr:              addr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      120 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	return &app{cfg: cfg, log: log, store: st, auth: authSvc, platform: platformSvc, box: box, deploy: deploySvc, server: srv}, nil
}

func runServe(args []string) int {
	fset := flag.NewFlagSet("gitage", flag.ContinueOnError)
	cfgPath := configPathFromFlags(fset)
	hostFlag := fset.String("host", "", "override server.host")
	portFlag := fset.Int("port", 0, "override server.port")
	if err := fset.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printUsage()
			return 0
		}
		return 2
	}
	cfg, err := platform.LoadConfig(*cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "配置错误:", err)
		return 1
	}
	if *hostFlag != "" {
		cfg.Server.Host = *hostFlag
	}
	if *portFlag != 0 {
		cfg.Server.Port = *portFlag
	}
	log := platform.InitLogger(cfg.Paths.LogDir, cfg.Log.Level, cfg.Log.File)
	defer log.Close()

	application, err := buildApp(cfg, log)
	if err != nil {
		log.Error("启动失败", "error", err)
		fmt.Fprintln(os.Stderr, "启动失败:", err)
		return 1
	}
	defer application.store.Close()

	// Optional one-time admin bootstrap via env (no hardcoded defaults).
	if bu := strings.TrimSpace(os.Getenv("GITAGE_BOOTSTRAP_ADMIN_USERNAME")); bu != "" {
		if bp := os.Getenv("GITAGE_BOOTSTRAP_ADMIN_PASSWORD"); bp != "" {
			if n, _ := application.store.CountUsers(); n == 0 {
				if _, err := application.auth.CreateAdmin(bu, bp, bu, ""); err != nil {
					log.Error("引导管理员创建失败", "error", err)
				} else {
					log.Info("已通过环境变量创建初始管理员", "username", bu)
				}
			}
		}
	}

	application.deploy.Start()
	if application.auth.SetupRequired() {
		if application.auth.SetupTokenFromEnv() {
			log.Info("首次初始化尚未完成：初始化接口仅允许本机访问，远程初始化需提供 GITAGE_SETUP_TOKEN 环境变量中的令牌")
		} else if tok := application.auth.SetupToken(); tok != "" {
			log.Warn("首次初始化尚未完成：/api/v1/setup/init 默认仅允许本机访问；远程初始化请提供一次性 setup token（也可通过 GITAGE_SETUP_TOKEN 预设）", "setupToken", tok)
		}
	}
	// Background maintenance: purge expired sessions for the lifetime of the process.
	go func() {
		_ = application.store.DeleteExpiredSessions()
		ticker := time.NewTicker(10 * time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			_ = application.store.DeleteExpiredSessions()
		}
	}()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		application.deploy.Content.BackfillIndexed(ctx)
	}()
	// Hook auto-sync: idempotently align platform webhooks on startup.
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		summary := application.platform.SyncAllHooks(ctx, nil, "")
		if summary.Disabled {
			log.Info("Webhook 自动维护已关闭")
		} else if summary.Synced+summary.Deleted+summary.Failed > 0 {
			log.Info("Webhook 自动维护完成", "synced", summary.Synced, "deleted", summary.Deleted, "failed", summary.Failed)
		}
	}()
	// Retention maintenance for deploy tasks and audit logs.
	go func() {
		service.RunRetentionCleanup(application.store, application.cfg, log)
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for range ticker.C {
			service.RunRetentionCleanup(application.store, application.cfg, log)
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errCh := make(chan error, 1)
	go func() {
		log.Info("gitage 启动", "addr", application.server.Addr, "version", Version, "publicUrl", cfg.Server.PublicURL)
		if err := application.server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()
	select {
	case <-ctx.Done():
		log.Info("收到退出信号，开始优雅关闭")
	case err := <-errCh:
		if err != nil {
			log.Error("HTTP 服务异常", "error", err)
		}
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_ = application.server.Shutdown(shutdownCtx)
	stopCtx, stopCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer stopCancel()
	application.deploy.Stop(stopCtx)
	log.Info("gitage 已退出")
	return 0
}

func runInitAdmin(args []string) int {
	fset := flag.NewFlagSet("init-admin", flag.ContinueOnError)
	cfgPath := configPathFromFlags(fset)
	username := fset.String("username", "admin", "admin username")
	password := fset.String("password", "", "admin password (or GITAGE_ADMIN_PASSWORD)")
	displayName := fset.String("display-name", "", "display name")
	email := fset.String("email", "", "email")
	if err := fset.Parse(args); err != nil {
		return 2
	}
	cfg, err := platform.LoadConfig(*cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "配置错误:", err)
		return 1
	}
	log := platform.InitLogger(cfg.Paths.LogDir, "error", false)
	defer log.Close()
	if err := cfg.EnsureDirs(); err != nil {
		fmt.Fprintln(os.Stderr, "初始化目录失败:", err)
		return 1
	}
	st, err := store.Open(cfg.Database.Path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "打开数据库失败:", err)
		return 1
	}
	defer st.Close()
	box, _ := platform.NewSecretBox(cfg.Security.MasterKey)
	service.LoadRuntimeOverridesWithBox(st, cfg, box)
	auth := service.NewAuthService(st, cfg, box, log)
	pw := *password
	if pw == "" {
		pw = os.Getenv("GITAGE_ADMIN_PASSWORD")
	}
	if pw == "" {
		// Interactive prompt when stdin is a terminal; otherwise fail.
		if info, err := os.Stdin.Stat(); err == nil && (info.Mode()&os.ModeCharDevice) != 0 {
			reader := bufio.NewReader(os.Stdin)
			fmt.Fprint(os.Stderr, "Password: ")
			line, _ := reader.ReadString('\n')
			pw = strings.TrimSpace(line)
		}
	}
	if pw == "" {
		fmt.Fprintln(os.Stderr, "必须通过 --password 或 GITAGE_ADMIN_PASSWORD 提供密码（至少 8 位）")
		return 1
	}
	u, err := auth.CreateAdmin(strings.TrimSpace(*username), pw, strings.TrimSpace(*displayName), strings.TrimSpace(*email))
	if err != nil {
		fmt.Fprintln(os.Stderr, "创建管理员失败:", err)
		return 1
	}
	_ = st.AppendAudit(&model.AuditLog{ActorUsername: "system", Action: "user.init_admin", Target: u.Username, Result: "success", Detail: "username=" + u.Username})
	fmt.Printf("管理员已创建: id=%s username=%s\n", u.ID, u.Username)
	return 0
}

// keep io imported for future use
var _ = io.EOF
var _ = filepath.Join
var _ = slog.LevelInfo
