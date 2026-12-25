// Package model contains shared entities, DTOs, and error definitions.
// It depends only on the standard library.
package model

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Error codes (fixed registry, see api-contract.md).
const (
	CodeUnauthorized       = "UNAUTHORIZED"
	CodeForbidden          = "FORBIDDEN"
	CodeNotFound           = "NOT_FOUND"
	CodeValidation         = "VALIDATION_ERROR"
	CodeConflict           = "CONFLICT"
	CodeDeploying          = "DEPLOYING"
	CodePayloadTooLarge    = "PAYLOAD_TOO_LARGE"
	CodeRateLimited        = "RATE_LIMITED"
	CodePreconditionFailed = "PRECONDITION_FAILED"
	CodeServiceUnavailable = "SERVICE_UNAVAILABLE"
	CodeInternal           = "INTERNAL"
	CodeMethodNotAllowed   = "METHOD_NOT_ALLOWED"
)

// APIError is the canonical application error mapped to the JSON error envelope.
type APIError struct {
	Code       string         `json:"code"`
	Message    string         `json:"message"`
	Details    map[string]any `json:"details,omitempty"`
	HTTPStatus int            `json:"-"`
	// Cause preserves the underlying error chain for logging only (never serialized).
	Cause error `json:"-"`
}

// Unwrap exposes the underlying cause to errors.Is/As and error-chain loggers.
func (e *APIError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

func (e *APIError) Error() string {
	if e == nil {
		return ""
	}
	return e.Code + ": " + e.Message
}

func NewError(status int, code, message string) *APIError {
	return &APIError{Code: code, Message: message, HTTPStatus: status}
}

func NewValidation(message string, details map[string]any) *APIError {
	return &APIError{Code: CodeValidation, Message: message, Details: details, HTTPStatus: http.StatusBadRequest}
}

func ErrNotFound(message string) *APIError {
	if message == "" {
		message = "资源不存在"
	}
	return NewError(http.StatusNotFound, CodeNotFound, message)
}

func ErrUnauthorized(message string) *APIError {
	if message == "" {
		message = "未登录或会话已失效"
	}
	return NewError(http.StatusUnauthorized, CodeUnauthorized, message)
}

func ErrForbidden(message string) *APIError {
	if message == "" {
		message = "无权限执行此操作"
	}
	return NewError(http.StatusForbidden, CodeForbidden, message)
}

func ErrConflict(message string) *APIError {
	return NewError(http.StatusConflict, CodeConflict, message)
}

func ErrInternal(err error) *APIError {
	if err == nil {
		return NewError(http.StatusInternalServerError, CodeInternal, "服务器内部错误")
	}
	return &APIError{Code: CodeInternal, Message: "服务器内部错误", Details: map[string]any{"cause": sanitizeInternal(err.Error())}, HTTPStatus: http.StatusInternalServerError, Cause: err}
}

func sanitizeInternal(s string) string {
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

// AsAPIError converts any error into an *APIError.
func AsAPIError(err error) *APIError {
	if err == nil {
		return nil
	}
	var ae *APIError
	if errors.As(err, &ae) {
		return ae
	}
	return ErrInternal(err)
}

func ValidationField(field, message string) *APIError {
	return NewValidation(message, map[string]any{"field": field})
}

// Common domain errors.
var (
	ErrNoAdmin         = NewError(http.StatusServiceUnavailable, CodeServiceUnavailable, "系统尚未初始化管理员，请先运行 gitage init-admin")
	ErrMasterKeyNeeded = NewError(http.StatusPreconditionFailed, CodePreconditionFailed, "未配置主密钥（security.master_key），无法处理加密凭据")
	ErrDeploying       = NewError(http.StatusServiceUnavailable, CodeDeploying, "项目正在部署，请稍后重试")
)

// Roles.
const (
	RoleAdmin   = "admin"
	RoleUser    = "user"
	RoleAuditor = "auditor"
)

// ValidRole reports whether r is a known role.
func ValidRole(r string) bool {
	return r == RoleAdmin || r == RoleUser || r == RoleAuditor
}

// Visibility values for repository bindings.
const (
	VisibilityPublic     = "public"
	VisibilityLoggedIn   = "logged_in"
	VisibilityRestricted = "restricted"
	VisibilityAdminOnly  = "admin_only"
)

// ValidVisibility reports whether v is a known visibility value.
func ValidVisibility(v string) bool {
	switch v {
	case VisibilityPublic, VisibilityLoggedIn, VisibilityRestricted, VisibilityAdminOnly:
		return true
	}
	return false
}

// Platforms.
const (
	PlatformGitea  = "gitea"
	PlatformGogs   = "gogs"
	PlatformGitLab = "gitlab"
	PlatformGitHub = "github"
)

func ValidPlatform(p string) bool {
	switch p {
	case PlatformGitea, PlatformGogs, PlatformGitLab, PlatformGitHub:
		return true
	}
	return false
}

// Auth types.
const (
	AuthToken = "token"
	AuthBasic = "basic"
)

func ValidAuthType(a string) bool { return a == AuthToken || a == AuthBasic }

// Deploy task statuses.
const (
	TaskQueued  = "queued"
	TaskRunning = "running"
	TaskSuccess = "success"
	TaskFailed  = "failed"
)

// Deploy task progress stages.
const (
	DeployStageQueued     = "queued"
	DeployStagePreparing  = "preparing"
	DeployStageSyncing    = "syncing"
	DeployStageBuilding   = "building"
	DeployStagePublishing = "publishing"
	DeployStageDone       = "done"
	DeployStageFailed     = "failed"
)

// Preview types.
const (
	PreviewOffice   = "office"
	PreviewPDF      = "pdf"
	PreviewImage    = "image"
	PreviewSVG      = "svg"
	PreviewMarkdown = "markdown"
	PreviewText     = "text"
	PreviewCode     = "code"
	PreviewDownload = "download"
)

// File info modes.
const (
	FileInfoOff     = "off"
	FileInfoLazy    = "lazy"
	FileInfoIndexed = "indexed"
)

// User is an admin/user account.
type User struct {
	ID           string `json:"id"`
	Username     string `json:"username"`
	PasswordHash string `json:"-"`
	DisplayName  string `json:"displayName"`
	Email        string `json:"email"`
	Role         string `json:"role"`
	Enabled      bool   `json:"enabled"`
	// SelfRegistered marks accounts created through public self-registration.
	// They are untrusted by default and cannot use platform credentials/bindings
	// until an administrator grants them trusted access.
	SelfRegistered bool `json:"selfRegistered,omitempty"`
	// Trusted grants access to platform features (credentials, bindings,
	// manual deploy) independently of the role. Admin-created users are trusted
	// by default; self-registered users are untrusted by default.
	Trusted bool `json:"trusted"`
	// PendingApproval marks self-registered accounts awaiting administrator
	// approval (disabled until approved).
	PendingApproval bool `json:"pendingApproval,omitempty"`
	// External marks a session-only identity authenticated by an external
	// provider (OIDC/OAuth2/LDAP). External identities never have a local
	// admin_user row; they carry only minimal identity data in the session.
	External bool `json:"external,omitempty"`
	// Provider is the external identity provider name for External users.
	Provider string `json:"provider,omitempty"`
	// ExternalSubject is the immutable subject claimed by the provider. It is
	// never exposed over HTTP and is only persisted in the session table.
	ExternalSubject string           `json:"-"`
	CreatedAt       time.Time        `json:"createdAt"`
	UpdatedAt       time.Time        `json:"updatedAt"`
	Identities      []AuthIdentity   `json:"identities,omitempty"`
}

type AuthIdentity struct {
	ID          string    `json:"id"`
	UserID      string    `json:"-"`
	Provider    string    `json:"provider"`
	Subject     string    `json:"subject"`
	Email       string    `json:"email"`
	DisplayName string    `json:"displayName"`
	RawJSON     string    `json:"-"`
	CreatedAt   time.Time `json:"createdAt"`
}

type Session struct {
	IDHash    string    `json:"-"`
	UserID    string    `json:"-"`
	ExpiresAt time.Time `json:"expiresAt"`
	CreatedAt time.Time `json:"createdAt"`
	UserAgent string    `json:"userAgent"`
	IP        string    `json:"ip"`
	// External identity fields carried by session-only external logins.
	// They are empty for local-user sessions.
	ExternalProvider    string `json:"-"`
	ExternalSubject     string `json:"-"`
	ExternalUsername    string `json:"-"`
	ExternalDisplayName string `json:"-"`
	ExternalEmail       string `json:"-"`
	ExternalRole        string `json:"-"`
	// Joined fields for admin session views.
	Username    string `json:"username,omitempty"`
	DisplayName string `json:"displayName,omitempty"`
}

type PlatformCredential struct {
	ID          string    `json:"id"`
	Platform    string    `json:"platform"`
	BaseURL     string    `json:"baseUrl"`
	AuthType    string    `json:"authType"`
	Username    string    `json:"username"`
	SecretEnc   string    `json:"-"`
	Name        string    `json:"name"`
	OwnerUserID string    `json:"ownerUserId"`
	Enabled     bool      `json:"enabled"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// CredentialRepo is one repository selectable when binding a credential.
type CredentialRepo struct {
	Owner         string `json:"owner"`
	Repo          string `json:"repo"`
	FullName      string `json:"fullName"`
	DefaultBranch string `json:"defaultBranch"`
	Description   string `json:"description"`
	Private       bool   `json:"private"`
	WebURL        string `json:"webUrl"`
}

// CredentialBranch is one branch selectable when binding a credential repository.
type CredentialBranch struct {
	Name    string `json:"name"`
	Default bool   `json:"default"`
}

// CredentialView is the masked API representation.
type CredentialView struct {
	ID           string    `json:"id"`
	Platform     string    `json:"platform"`
	BaseURL      string    `json:"baseUrl"`
	AuthType     string    `json:"authType"`
	Username     string    `json:"username"`
	Name         string    `json:"name"`
	SecretMasked string    `json:"secretMasked"`
	SecretLast4  string    `json:"secretLast4"`
	OwnerUserID  string    `json:"ownerUserId"`
	OwnerName    string    `json:"ownerUsername,omitempty"`
	Enabled      bool      `json:"enabled"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

type RepositoryBinding struct {
	ID               string `json:"id"`
	CredentialID     string `json:"credentialId"`
	Owner            string `json:"owner"`
	OwnerUserID      string `json:"ownerUserId"`
	Repo             string `json:"repo"`
	Branch           string `json:"branch"`
	BranchKey        string `json:"branchKey"`
	WebhookSecretEnc string `json:"-"`
	HookURL          string `json:"hookUrl"`
	WebhookID        string `json:"webhookId"`
	// HookName is the user-specified platform hook name; empty means the
	// auto-generated default name (see EffectiveHookName).
	HookName string `json:"hookName,omitempty"`
	// HookNameEffective is the read-only effective hook name (custom name when
	// set, otherwise the auto default name) computed by the backend.
	HookNameEffective string `json:"hookNameEffective"`
	Enabled           bool   `json:"enabled"`
	// Visibility controls who can view the published content: public (default),
	// logged_in, restricted (owner + admins + explicitly allowed users), admin_only.
	Visibility string `json:"visibility"`
	// AutoDeploy controls whether webhook push/tag events deploy automatically.
	AutoDeploy        bool      `json:"autoDeploy"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
	CredentialName    string    `json:"credentialName,omitempty"`
	Platform          string    `json:"platform,omitempty"`
	OwnerUsername     string    `json:"ownerUsername,omitempty"`
	CredentialEnabled bool      `json:"credentialEnabled"`
	// Disk usage of this branch on the server: published content plus checkout cache.
	SizeBytes         int64 `json:"sizeBytes"`
	ContentSizeBytes  int64 `json:"contentSizeBytes"`
	CheckoutSizeBytes int64 `json:"checkoutSizeBytes"`
}

type DeployTask struct {
	ID                  string    `json:"id"`
	RepositoryBindingID string    `json:"bindingId"`
	DeliveryID          string    `json:"deliveryId"`
	Event               string    `json:"event"`
	Ref                 string    `json:"ref"`
	Branch              string    `json:"branch"`
	CommitBefore        string    `json:"commitBefore"`
	CommitAfter         string    `json:"commitAfter"`
	Status              string    `json:"status"`
	Error               string    `json:"error"`
	Attempt             int       `json:"attempt"`
	Progress            int       `json:"progress"`
	ProgressStage       string    `json:"progressStage"`
	ProgressDetail      string    `json:"progressDetail"`
	PayloadJSON         string    `json:"-"`
	PushJSON            string    `json:"-"`
	CreatedAt           time.Time `json:"createdAt"`
	StartedAt           time.Time `json:"startedAt"`
	FinishedAt          time.Time `json:"finishedAt"`
	// Joined fields for API views.
	Owner     string `json:"owner,omitempty"`
	Repo      string `json:"repo,omitempty"`
	BranchKey string `json:"branchKey,omitempty"`
}

type AuditLog struct {
	ID            string    `json:"id"`
	ActorUserID   string    `json:"actorUserId"`
	ActorUsername string    `json:"actorUsername"`
	Action        string    `json:"action"`
	Target        string    `json:"target"`
	Result        string    `json:"result"`
	IP            string    `json:"ip"`
	Detail        string    `json:"detail,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
}

type FileMeta struct {
	User    string `json:"user"`
	Date    string `json:"date"`
	Message string `json:"message"`
}

type PageConfig struct {
	Type        string   `json:"type"`
	Path        string   `json:"path"`
	Index       string   `json:"index"`
	Branch      string   `json:"branch"`
	Tag         bool     `json:"tag"`
	Ignore      []string `json:"ignore"`
	ContentRoot string   `json:"contentRoot"`
	HasIndex    bool     `json:"hasIndex"`
}

// BranchConfigFileNames lists the supported branch content config file names
// in priority order (highest first). The first existing file wins.
var BranchConfigFileNames = []string{
	"gitage.config.json",
	"gitage.config.yml",
	"gitage.config.yaml",
	"gitage.config.toml",
}

// IsBranchConfigFileName reports whether name is a supported branch config file.
func IsBranchConfigFileName(name string) bool {
	for _, n := range BranchConfigFileNames {
		if n == name {
			return true
		}
	}
	return false
}

// BranchConfig is the raw gitage.config.* shape (legacy JSON compatible; also
// accepts YAML and TOML encodings with the same field semantics).
type BranchConfig struct {
	Type   string   `json:"type,omitempty" yaml:"type,omitempty" toml:"type,omitempty"`
	Path   string   `json:"path,omitempty" yaml:"path,omitempty" toml:"path,omitempty"`
	Index  string   `json:"index,omitempty" yaml:"index,omitempty" toml:"index,omitempty"`
	Branch string   `json:"branch,omitempty" yaml:"branch,omitempty" toml:"branch,omitempty"`
	Tag    bool     `json:"tag,omitempty" yaml:"tag,omitempty" toml:"tag,omitempty"`
	Ignore []string `json:"ignore,omitempty" yaml:"ignore,omitempty" toml:"ignore,omitempty"`
}

type ProjectItem struct {
	Owner     string         `json:"owner"`
	Repo      string         `json:"repo"`
	Branch    string         `json:"branch"`
	BranchKey string         `json:"branchKey"`
	Push      map[string]any `json:"push"`
	Readme    string         `json:"readme"`
	UpdatedAt time.Time      `json:"updatedAt"`
}

type BranchOverview struct {
	Owner       string         `json:"owner"`
	Repo        string         `json:"repo"`
	Branch      string         `json:"branch"`
	BranchKey   string         `json:"branchKey"`
	Config      BranchConfig   `json:"config"`
	Push        map[string]any `json:"push"`
	PageConfig  PageConfig     `json:"pageConfig"`
	Readme      string         `json:"readme"`
	RepoURL     string         `json:"repoUrl"`
	BranchURL   string         `json:"branchUrl"`
	EditURLBase string         `json:"editUrlBase"`
	UpdatedAt   time.Time      `json:"updatedAt"`
}

type TreeNode struct {
	Name        string   `json:"name"`
	Path        string   `json:"path"`
	Type        string   `json:"type"`
	Ext         string   `json:"ext"`
	Size        int64    `json:"size"`
	IsImage     bool     `json:"isImage"`
	IsSvg       bool     `json:"isSvg"`
	PreviewType string   `json:"previewType"`
	Meta        FileMeta `json:"meta"`
}

type CatalogNode struct {
	Type     string        `json:"type"`
	Name     string        `json:"name"`
	Children []CatalogNode `json:"children,omitempty"`
	Ext      string        `json:"ext,omitempty"`
	File     string        `json:"file,omitempty"`
	Meta     FileMeta      `json:"meta"`
}

type DeployStatus struct {
	State    string      `json:"state"`
	Task     *DeployTask `json:"task,omitempty"`
	LastTask *DeployTask `json:"lastTask,omitempty"`
}

// PasswordPolicyResponse exposes the runtime password requirements to clients.
type PasswordPolicyResponse struct {
	MinLength     int  `json:"minLength"`
	RequireUpper  bool `json:"requireUpper"`
	RequireLower  bool `json:"requireLower"`
	RequireDigit  bool `json:"requireDigit"`
	RequireSymbol bool `json:"requireSymbol"`
}

type ListResponse struct {
	Items    any `json:"items"`
	Total    int `json:"total"`
	Page     int `json:"page"`
	PageSize int `json:"pageSize"`
}

type MetaResponse struct {
	Name               string                 `json:"name"`
	Description        string                 `json:"description"`
	KKFileViewURL      string                 `json:"kkFileViewUrl"`
	EnableFileInfo     bool                   `json:"enableFileInfo"`
	FileInfoMode       string                 `json:"fileInfoMode"`
	Features           map[string]any         `json:"features"`
	Version            string                 `json:"version"`
	Timezone           string                 `json:"timezone"`
	AllowDownload      bool                   `json:"allowDownload"`
	AllowAnonymous     bool                   `json:"allowAnonymous"`
	MaintenanceMode    bool                   `json:"maintenanceMode"`
	MaintenanceMessage string                 `json:"maintenanceMessage"`
	Announcement       string                 `json:"announcement"`
	PasswordPolicy     PasswordPolicyResponse `json:"passwordPolicy"`
}

// ErrorEnvelope is the JSON error body.
type ErrorEnvelope struct {
	Error *APIError `json:"error"`
}

// Event names normalized for internal task records.
const (
	EventPush   = "push"
	EventTag    = "tag"
	EventManual = "manual"
)

// FormatError is a helper for building validation errors with field context.
func FormatError(format string, args ...any) string {
	return fmt.Sprintf(format, args...)
}

// IsValidOwnerOrRepo checks the allowed segment pattern used by bindings and URLs.
func IsValidOwnerOrRepo(s string) bool {
	if s == "" || len(s) > 100 {
		return false
	}
	c0 := s[0]
	if !((c0 >= 'a' && c0 <= 'z') || (c0 >= 'A' && c0 <= 'Z') || (c0 >= '0' && c0 <= '9')) {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-'
		if !ok {
			return false
		}
	}
	return true
}

// IsValidOwnerPath validates a multi-segment owner path used by GitLab nested
// subgroup namespaces such as "group/sub". Each segment must be a valid
// owner/repo segment (no empty, "." or ".." segments).
func IsValidOwnerPath(s string) bool {
	if s == "" || len(s) > 255 {
		return false
	}
	for _, seg := range strings.Split(s, "/") {
		if !IsValidOwnerOrRepo(seg) {
			return false
		}
	}
	return true
}

// TimeToString converts a time to RFC3339 UTC, or "" for zero time.
func TimeToString(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// ParseTime parses RFC3339 timestamps into UTC; returns zero on failure.
func ParseTime(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC()
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC()
	}
	if t, err := time.Parse("2006-01-02 15:04:05", s); err == nil {
		return t.UTC()
	}
	return time.Time{}
}
