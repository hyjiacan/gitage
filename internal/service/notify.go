package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gitage/internal/model"
	"gitage/internal/platform"
)

const (
	notifyAttempts        = 3
	notifyRequestTimeout  = 10 * time.Second
	notifyMaxErrorSummary = 500
	notifyMaxResponseBody = 4 << 10
)

// DeployFailureNotification is the compact JSON sent to the configured webhook.
type DeployFailureNotification struct {
	Event      string `json:"event"`
	TaskID     string `json:"taskId"`
	Owner      string `json:"owner"`
	Repo       string `json:"repo"`
	Branch     string `json:"branch"`
	Error      string `json:"error"`
	FinishedAt string `json:"finishedAt"`
}

// ValidateDeployNotifyURL validates the deploy failure notification URL and
// rejects obvious SSRF targets (loopback, link-local, multicast, embedded credentials).
func ValidateDeployNotifyURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if err := platform.ValidatePublicHTTPURL(raw); err != nil {
		return err
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return fmt.Errorf("地址格式不正确")
	}
	if blockedNotifyHost(u.Hostname()) {
		return fmt.Errorf("通知地址不允许指向本机、链路本地或组播地址")
	}
	return nil
}

func blockedNotifyHost(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if host == "" {
		return true
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast()
	}
	return false
}

func newNotifyHTTPClient(allowLoopback bool) *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			if !allowLoopback && blockedNotifyHost(host) {
				return nil, fmt.Errorf("通知目标地址被 SSRF 策略拒绝")
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			for _, ip := range ips {
				if !allowLoopback && (ip.IP.IsLoopback() || ip.IP.IsUnspecified() || ip.IP.IsLinkLocalUnicast() || ip.IP.IsLinkLocalMulticast() || ip.IP.IsMulticast()) {
					return nil, fmt.Errorf("通知目标解析地址被 SSRF 策略拒绝")
				}
			}
			if len(ips) == 0 {
				return nil, fmt.Errorf("无法解析通知目标地址")
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
		},
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: notifyRequestTimeout,
		MaxIdleConns:          4,
		IdleConnTimeout:       30 * time.Second,
	}
	return &http.Client{
		Timeout:   notifyRequestTimeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// notifyDeployFailure sends a compact failure notification asynchronously.
// It never blocks the deploy queue; failures are only logged and audited.
func (d *DeployService) notifyDeployFailure(task model.DeployTask, msg string) {
	target := d.Cfg.DeployFailureWebhookURL()
	if target == "" {
		return
	}
	if err := ValidateDeployNotifyURL(target); err != nil {
		if !d.NotifyAllowLoopbackForTest || platform.ValidatePublicHTTPURL(target) != nil {
			if d.Log != nil {
				d.Log.ForComponent(componentDeploy).Warn("部署失败通知地址不合法，已跳过",
					"event", "deploy.notify_failed",
					"taskId", task.ID,
					"repo", task.Owner+"/"+task.Repo,
					"error", platform.ErrorString(err),
				)
			}
			writeAudit(d.Store, "", "system", "deploy.notify", task.Owner+"/"+task.Repo+"@"+task.Branch, "failure", "", "task="+task.ID+" invalid url")
			return
		}
	}
	summary := msg
	if len(summary) > notifyMaxErrorSummary {
		summary = summary[:notifyMaxErrorSummary]
	}
	payload := DeployFailureNotification{
		Event:      "deploy.failed",
		TaskID:     task.ID,
		Owner:      task.Owner,
		Repo:       task.Repo,
		Branch:     task.Branch,
		Error:      summary,
		FinishedAt: time.Now().UTC().Format(time.RFC3339),
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return
	}
	allowLoopback := d.NotifyAllowLoopbackForTest
	baseDelay := d.NotifyRetryBaseDelay
	if baseDelay <= 0 {
		baseDelay = time.Second
	}
	targetRepo := task.Owner + "/" + task.Repo + "@" + task.Branch
	taskID := task.ID
	go func() {
		client := newNotifyHTTPClient(allowLoopback)
		var lastErr error
		for attempt := 1; attempt <= notifyAttempts; attempt++ {
			req, rerr := http.NewRequest(http.MethodPost, target, bytes.NewReader(body))
			if rerr != nil {
				lastErr = rerr
				break
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("User-Agent", "gitage-deploy-notifier")
			resp, derr := client.Do(req)
			if derr == nil {
				if resp.Body != nil {
					_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, notifyMaxResponseBody))
					resp.Body.Close()
				}
				if resp.StatusCode >= 200 && resp.StatusCode < 300 {
					writeAudit(d.Store, "", "system", "deploy.notify", targetRepo, "success", "", "task="+taskID+" attempt="+fmt.Sprintf("%d", attempt))
					return
				}
				lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			} else {
				lastErr = derr
			}
			if attempt < notifyAttempts {
				select {
				case <-time.After(time.Duration(attempt) * baseDelay):
				case <-d.ctx.Done():
					return
				}
			}
		}
		if d.Log != nil && lastErr != nil {
			d.Log.ForComponent(componentDeploy).Warn("部署失败通知发送失败",
				"event", "deploy.notify_failed",
				"taskId", taskID,
				"repo", targetRepo,
				"attempt", notifyAttempts,
				"error", platform.ErrorString(lastErr),
			)
		}
		writeAudit(d.Store, "", "system", "deploy.notify", targetRepo, "failure", "", "task="+taskID)
	}()
}
