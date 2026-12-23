package platform

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"gitage/internal/model"
)

// GitCredential holds credentials used only via environment variables (never argv/URL).
type GitCredential struct {
	Username string
	Password string
}

// GitRunner runs git CLI commands through argument arrays with a sanitized environment.
type GitRunner struct {
	AskpassPath string
	Timeout     time.Duration
	// Log optionally receives structured git execution logs (never env/credentials).
	Log *slog.Logger
}

// DefaultAskpassPath returns the path to use for GIT_ASKPASS.
// When running as the gitage binary, the binary itself handles askpass via GITAGE_ASKPASS=1.
// Under `go test` (test binary), a static helper script is generated in dataDir.
func DefaultAskpassPath(dataDir string) (string, error) {
	exe, err := os.Executable()
	if err == nil && exe != "" {
		base := strings.ToLower(filepath.Base(exe))
		if !strings.HasSuffix(base, ".test") && !strings.HasSuffix(base, ".test.exe") && !strings.Contains(base, "tmp") {
			return exe, nil
		}
	}
	if dataDir == "" {
		dataDir = os.TempDir()
	}
	dir := filepath.Join(dataDir, "askpass")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if runtime.GOOS == "windows" {
		p := filepath.Join(dir, "askpass.cmd")
		script := "@echo off\r\nsetlocal EnableDelayedExpansion\r\nset \"P=%~1\"\r\necho !P! | findstr /I \"sername\" >nul\r\nif %errorlevel%==0 (\r\n  echo !GITAGE_GIT_USERNAME!\r\n) else (\r\n  echo !GITAGE_GIT_PASSWORD!\r\n)\r\n"
		if err := os.WriteFile(p, []byte(script), 0o700); err != nil {
			return "", err
		}
		return p, nil
	}
	p := filepath.Join(dir, "askpass.sh")
	script := "#!/bin/sh\ncase \"$1\" in\n  *sername*) printf '%s\\n' \"$GITAGE_GIT_USERNAME\" ;;\n  *) printf '%s\\n' \"$GITAGE_GIT_PASSWORD\" ;;\nesac\n"
	if err := os.WriteFile(p, []byte(script), 0o700); err != nil {
		return "", err
	}
	return p, nil
}

// AskpassAnswer returns the answer for a git askpass prompt from env.
func AskpassAnswer(prompt string) string {
	lower := strings.ToLower(prompt)
	if strings.Contains(lower, "username") || strings.Contains(lower, "user") || strings.Contains(lower, "account") || strings.Contains(lower, "login") {
		return os.Getenv("GITAGE_GIT_USERNAME")
	}
	return os.Getenv("GITAGE_GIT_PASSWORD")
}

// Env builds the sanitized environment for git commands.
// Credentials are passed only through env vars consumed by the askpass helper.
func (r *GitRunner) Env(cred *GitCredential) []string {
	var env []string
	for _, kv := range os.Environ() {
		upper := strings.ToUpper(kv)
		if strings.HasPrefix(upper, "GIT_TERMINAL_PROMPT=") ||
			strings.HasPrefix(upper, "GIT_ASKPASS=") ||
			strings.HasPrefix(upper, "GITAGE_GIT_USERNAME=") ||
			strings.HasPrefix(upper, "GITAGE_GIT_PASSWORD=") ||
			strings.HasPrefix(upper, "GITAGE_ASKPASS=") ||
			strings.HasPrefix(upper, "GIT_DIR=") ||
			strings.HasPrefix(upper, "GIT_WORK_TREE=") ||
			strings.HasPrefix(upper, "GIT_INDEX_FILE=") ||
			strings.HasPrefix(upper, "GIT_CONFIG_PARAMETERS=") ||
			strings.HasPrefix(upper, "SSH_ASKPASS=") ||
			strings.HasPrefix(upper, "GIT_SSH_COMMAND=") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "GIT_TERMINAL_PROMPT=0")
	if r.AskpassPath != "" {
		env = append(env, "GIT_ASKPASS="+r.AskpassPath)
		env = append(env, "GIT_ASKPASS_REQUIRE=force")
		if strings.HasSuffix(strings.ToLower(r.AskpassPath), ".cmd") || strings.HasSuffix(strings.ToLower(r.AskpassPath), ".sh") {
			// helper script reads env directly
		} else {
			env = append(env, "GITAGE_ASKPASS=1")
		}
	}
	if cred != nil {
		env = append(env, "GITAGE_GIT_USERNAME="+cred.Username)
		env = append(env, "GITAGE_GIT_PASSWORD="+cred.Password)
	} else {
		env = append(env, "GITAGE_GIT_USERNAME=", "GITAGE_GIT_PASSWORD=")
	}
	return env
}

// Run executes git with args in dir. If cred is non-nil, credentials are injected via env only.
func (r *GitRunner) Run(ctx context.Context, dir string, cred *GitCredential, args ...string) (string, error) {
	timeout := r.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	fullArgs := append([]string{"-c", "credential.helper="}, args...)
	cmd := exec.CommandContext(cctx, "git", fullArgs...)
	cmd.Dir = dir
	cmd.Env = r.Env(cred)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	start := time.Now()
	err := cmd.Run()
	durationMs := time.Since(start).Milliseconds()
	verb := firstGitVerb(args)
	var secrets []string
	if cred != nil && cred.Password != "" {
		secrets = append(secrets, cred.Password)
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		msg = SanitizeErrorSummary(msg, secrets...)
		timedOut := errors.Is(cctx.Err(), context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded)
		exitCode := 0
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else if _, ok := err.(*exec.Error); ok {
			exitCode = -1
		}
		if r.Log != nil {
			redactedArgs := RedactString(strings.Join(args, " "), secrets...)
			r.Log.Warn("git 命令失败",
				"event", "git.exec",
				"component", "git",
				"verb", verb,
				"args", TruncateString(redactedArgs, 500),
				"dir", dir,
				"exitCode", exitCode,
				"timeout", timedOut,
				"durationMs", durationMs,
				"stderr", TruncateString(msg, 1000),
				"error", ErrorString(fmt.Errorf("%s: %w", msg, err), secrets...),
			)
		}
		cause := err
		if timedOut {
			cause = fmt.Errorf("timeout after %s: %w", timeout, err)
		}
		return stdout.String(), fmt.Errorf("git %s 失败: %s: %w", verb, msg, cause)
	}
	if r.Log != nil {
		redactedArgs := RedactString(strings.Join(args, " "), secrets...)
		r.Log.Debug("git 命令完成",
			"event", "git.exec",
			"component", "git",
			"verb", verb,
			"args", TruncateString(redactedArgs, 500),
			"dir", dir,
			"durationMs", durationMs,
		)
	}
	return stdout.String(), nil
}

func firstGitVerb(args []string) string {
	for _, a := range args {
		if a == "" || strings.HasPrefix(a, "-") {
			continue
		}
		return a
	}
	return "command"
}

// DeriveCloneURL builds a clone URL from credential base_url and owner/repo (never from webhook payload).
func DeriveCloneURL(platformName, baseURL, owner, repo string) string {
	base := strings.TrimRight(baseURL, "/")
	switch platformName {
	case model.PlatformGitHub:
		if strings.HasSuffix(base, "/api/v3") {
			base = strings.TrimSuffix(base, "/api/v3")
		}
		if base == "https://api.github.com" || base == "http://api.github.com" {
			base = strings.Replace(base, "api.github.com", "github.com", 1)
		}
	case model.PlatformGitea, model.PlatformGogs:
		base = strings.TrimSuffix(base, "/api/v1")
	case model.PlatformGitLab:
		base = strings.TrimSuffix(base, "/api/v4")
	}
	return base + "/" + owner + "/" + repo + ".git"
}

// GitCredentialFor builds the askpass identity for a platform credential.
func GitCredentialFor(platformName, authType, username, secret string) *GitCredential {
	if authType == model.AuthBasic {
		return &GitCredential{Username: username, Password: secret}
	}
	user := username
	if user == "" {
		switch platformName {
		case model.PlatformGitLab:
			user = "oauth2"
		default:
			user = "x-access-token"
		}
	}
	return &GitCredential{Username: user, Password: secret}
}
