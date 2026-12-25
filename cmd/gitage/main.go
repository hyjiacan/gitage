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
	"gitage/internal/platform"
	"gitage/internal/service"
	"gitage/internal/store"
	"gitage/web"
)

// Version is injected at build time via -ldflags "-X main.Version=...".
var Version = "dev"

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
	p := fs.String("config", "", "path to config YAML")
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
	st, err := store.Open(cfg.Database.Path, log.ForComponent("store"))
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
			return nil, errors.New("存在加密存储的凭据/Webhook Secret/认证密钥，但未配置主密钥（security.master_key）；已按 fail-closed 策略拒绝启动")
		}
	}
	// Apply runtime overrides after the secret box exists so encrypted auth secrets can be decrypted.
	service.LoadRuntimeOverridesWithBoxAndLog(st, cfg, box, log)
	// Apply persisted runtime log.level (if any) to the shared LevelVar.
	if log != nil {
		log.SetLevel(cfg.LogLevel())
	}

	askpass, err := platform.DefaultAskpassPath(cfg.Paths.DataDir)
	if err != nil {
		log.ForComponent("git").Warn("初始化 git askpass 失败", "event", "git.askpass_init_failed", "error", platform.ErrorString(err))
	}
	git := &platform.GitRunner{AskpassPath: askpass, Log: log.ForComponent("git")}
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

	webFS, err := fs.Sub(web.DistFS, "dist")
	if err != nil {
		st.Close()
		return nil, fmt.Errorf("加载嵌入前端资源失败: %w", err)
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
	log := platform.InitLoggerWithConfig(cfg.Paths.LogDir, cfg.Log)
	defer log.Close()

	application, err := buildApp(cfg, log)
	if err != nil {
		log.Error("启动失败", "event", "server.start_failed", "component", "main", "error", platform.ErrorString(err))
		fmt.Fprintln(os.Stderr, "启动失败:", err)
		return 1
	}
	defer application.store.Close()

	application.deploy.Start()
	if application.auth.SetupRequired() {
		if application.auth.SetupToken() != "" {
			log.Info("首次初始化尚未完成：请访问 /manage 初始化页面创建管理员（已配置 security.setup_token，远程初始化需填写该令牌）")
		} else {
			log.Warn("首次初始化尚未完成：请访问 /manage 初始化页面创建初始管理员（用户名与密码在页面设置）")
		}
	}
	// Background maintenance: purge expired sessions for the lifetime of the process.
	go func() {
		purge := func() {
			if err := application.store.DeleteExpiredSessions(); err != nil {
				log.ForComponent("maintenance").Warn("清理过期会话失败",
					"event", "maintenance.session_cleanup_failed",
					"error", platform.ErrorString(err),
				)
			}
		}
		purge()
		ticker := time.NewTicker(10 * time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			purge()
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
			log.ForComponent("platform").Info("Webhook 自动维护已关闭", "event", "platform.hook_sync_disabled")
		} else if summary.Synced+summary.Deleted+summary.Failed > 0 {
			log.ForComponent("platform").Info("Webhook 自动维护完成",
				"event", "platform.hook_sync_done",
				"synced", summary.Synced,
				"deleted", summary.Deleted,
				"failed", summary.Failed,
			)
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
		log.Info("gitage 启动前摘要",
			"event", "server.start",
			"component", "main",
			"version", Version,
			"addr", application.server.Addr,
			"config", *cfgPath,
			"publicUrl", cfg.Server.PublicURL,
			"projectRoot", cfg.Paths.ProjectRoot,
			"checkoutRoot", cfg.Paths.CheckoutRoot,
			"logDir", cfg.Paths.LogDir,
			"dataDir", cfg.Paths.DataDir,
			"database", cfg.Database.Path,
			"logLevel", cfg.Log.Level,
			"logFile", cfg.Log.File,
			"logSource", cfg.Log.Source,
			"logAccessEnabled", cfg.Log.AccessEnabled(),
			"logAccessSeparateFile", cfg.Log.AccessSeparateFile(),
			"logRotateMaxSizeMb", cfg.Log.Rotation.Normalized().MaxSizeMB,
			"logRotateMaxBackups", cfg.Log.Rotation.Normalized().MaxBackups,
			"logRotateMaxAgeDays", cfg.Log.Rotation.Normalized().MaxAgeDays,
			"logRotateCompress", cfg.Log.Rotation.CompressValue(),
			"fileInfoMode", cfg.FileInfo.Mode,
			"hookVerifySignature", cfg.HookVerifySignature(),
		)
		if !cfg.HookVerifySignature() {
			log.Warn("Webhook 验签已关闭：将跳过所有 Webhook 签名校验，存在伪造请求风险",
				"event", "webhook.signature_verification_disabled",
				"component", "webhook",
			)
		}
		log.Info("gitage 启动", "event", "server.ready", "component", "main", "addr", application.server.Addr, "version", Version)
		if err := application.server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()
	select {
	case <-ctx.Done():
		log.Info("收到退出信号，开始优雅关闭", "event", "server.shutdown", "component", "main")
	case err := <-errCh:
		if err != nil {
			log.Error("HTTP 服务异常", "event", "server.error", "component", "main", "error", platform.ErrorString(err))
		}
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := application.server.Shutdown(shutdownCtx); err != nil {
		log.Error("HTTP 服务优雅关闭失败",
			"event", "server.shutdown_failed",
			"component", "main",
			"timeout", errors.Is(err, context.DeadlineExceeded),
			"error", platform.ErrorString(err),
		)
	}
	stopCtx, stopCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer stopCancel()
	stopDone := make(chan struct{})
	go func() {
		application.deploy.Stop(stopCtx)
		close(stopDone)
	}()
	select {
	case <-stopDone:
	case <-stopCtx.Done():
		log.Warn("等待部署任务停止超时",
			"event", "server.stop_timeout",
			"component", "main",
			"error", platform.ErrorString(stopCtx.Err()),
		)
	}
	log.Info("gitage 已退出", "event", "server.stopped", "component", "main")
	return 0
}

func runInitAdmin(args []string) int {
	fset := flag.NewFlagSet("init-admin", flag.ContinueOnError)
	cfgPath := configPathFromFlags(fset)
	username := fset.String("username", "admin", "admin username")
	password := fset.String("password", "", "admin password")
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
	st, err := store.Open(cfg.Database.Path, log.ForComponent("store"))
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
		// Interactive prompt when stdin is a terminal; otherwise fail.
		if info, err := os.Stdin.Stat(); err == nil && (info.Mode()&os.ModeCharDevice) != 0 {
			reader := bufio.NewReader(os.Stdin)
			fmt.Fprint(os.Stderr, "Password: ")
			line, _ := reader.ReadString('\n')
			pw = strings.TrimSpace(line)
		}
	}
	if pw == "" {
		fmt.Fprintln(os.Stderr, "必须通过 --password 提供密码（至少 8 位）")
		return 1
	}
	u, err := auth.CreateAdmin(strings.TrimSpace(*username), pw, strings.TrimSpace(*displayName), strings.TrimSpace(*email))
	if err != nil {
		fmt.Fprintln(os.Stderr, "创建管理员失败:", err)
		return 1
	}
	st.WriteAudit("", "system", "user.init_admin", u.Username, "success", "", "username="+u.Username)
	fmt.Printf("管理员已创建: id=%s username=%s\n", u.ID, u.Username)
	return 0
}

// keep io imported for future use
var _ = io.EOF
var _ = filepath.Join
var _ = slog.LevelInfo
