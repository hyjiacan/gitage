---
name: 'Gitage Rewrite (Go + Gin / Vue 3)'
type: architecture-spine
purpose: build-substrate
altitude: initiative
paradigm: 'modular monolith (flat Go packages) + Vue 3 SPA'
scope: 'Rewriting Gitage Node.js server as Go + Gin backend and Vue 3 SPA frontend at repo root on branch rewrite-go-vue (legacy Node.js code moved to legacy/), preserving legacy URLs and project artifact formats'
status: final
created: '2026-12-17'
updated: '2026-12-17'
binds: [FR-1, FR-2, FR-3, FR-4, FR-5, FR-6]
sources: ['_bmad-output/planning-artifacts/requirements-spec.md', '_bmad-output/planning-artifacts/architecture-design.md']
companions: ['DESIGN.md']
---

# Architecture Spine — Gitage Rewrite

## Design Paradigm

Modular monolith: one Go binary exposes a REST API, legacy-compatible file endpoints, webhook endpoint, and the embedded Vue 3 SPA. Go code lives at the repository root in four flat internal packages — `handler`, `service`, `store`, `platform` — plus `model`, with one-way dependencies. Metadata lives in a single SQLite database; content truth stays on disk under `projects/`. Git is driven by the system `git` CLI through argument arrays, wrapped thinly in `platform`.

```mermaid
flowchart LR
  subgraph Browser["Vue 3 SPA (embedded)"]
    UI["Pages / Router / Stores"]
  end
  subgraph Go["Go + Gin single binary"]
    H["internal/handler<br/>HTTP, middleware, binding"]
    S["internal/service<br/>business rules"]
    ST["internal/store<br/>SQLite, cache, content index"]
    P["internal/platform<br/>git CLI, files, platform APIs, kkFileView config"]
    M["internal/model<br/>shared types"]
  end
  DB[("SQLite<br/>data/gitage.db")]
  DISK[("projects/ + repos/<br/>content truth")]
  GIT["git CLI"]
  PLAT["Git platforms<br/>Gitea/Gogs/GitLab/GitHub"]
  KK["kkFileView"]

  UI -->|"/api/v1, /raw, /hook/"| H
  H --> S
  S --> ST
  S --> P
  H --> M
  S --> M
  ST --> M
  P --> M
  ST --> DB
  P --> DISK
  P --> GIT
  P --> PLAT
  UI -.->|"iframe preview URL"| KK
  KK -.->|"GET /raw/..."| H
```

## Invariants & Rules

### AD-1 — Legacy URL compatibility, route precedence, and branch addressing

- **Binds:** FR-1.1, FR-2, FR-3, FR-6, all routes, Vue router
- **Prevents:** SPA routes and backend routes competing for the same paths; ambiguous branch addressing; breaking bookmarks, document-relative links, and kkFileView fetch URLs
- **Rule:** Route precedence is fixed: `/api/v1/**` → `/hook/` → `/raw/**` → `/assets/**` → `/healthz` → known SPA page paths (`/`, `/projects/**`, `/about` → public `index.html`; `/manage/**` → admin `admin.html`; both with history fallback) → SPA fallback (public `index.html`, HTTP 200). Unmatched `/api/v1/**` returns a JSON 404 error envelope; legacy `/api/tokens/**` is retired and returns JSON 404 (not SPA HTML); unmatched non-page paths return the public SPA 404 view.
- **Rule (paths):** `/raw/:user/:project/:branch/**` keeps legacy semantics: the served root is `projects/<owner>/<repo>/<branch>/<gitage.config.json path or "docs">`, except `/raw/:user/:project/:branch/readme.(md|markdown|txt|text)` which resolves against the branch root. Directory requests return `<dir>/index.html` if present, otherwise 302 to the SPA browser page `/projects/<owner>/<repo>/<branch>/<relative-dir>`. `/raw` is anonymous read-only, serves exact on-disk bytes (no transcoding), supports `Range`, `ETag`, and `?download` attachment. While a deploy task for the triple is `queued` or `running`, `/raw/**` returns 503 `Retry-After`; SPA pages render a deploying banner from the deploy-status API.
- **Rule (addressing):** `owner` and `repo` are single URL path segments matching `^[A-Za-z0-9][A-Za-z0-9._-]*$`. Branch names may contain `/` and are represented everywhere in paths by a reversible `branchKey`: escape `~` as `~~` and `/` as `~` (e.g. `feature/x` → `feature~x`), used as the single URL segment and the directory name under `projects/<owner>/<repo>/<branchKey>/`. Legacy single-segment branch directories (no `~`) remain valid unchanged. Branch names containing other characters invalid on Windows/Linux file paths or unsafe as path segments (`\`, `:`, `*`, `?`, `"`, `<`, `>`, `|`, control chars, trailing dot/space, `.`/`..`, trailing `.lock`) are rejected at binding/validation time. API JSON exposes the real `branch` name and the `branchKey`; path-addressed APIs use `branchKey`. Tag/config trigger mode deploys into the binding's configured branchKey directory, never a separate tag-named directory. Legacy 301 behavior is preserved only for SPA page paths: a path without a trailing slash whose last segment has no extension redirects 301 to the same path with `/` appended, preserving the query string. `POST /hook/` remains the single webhook entry path.

### AD-2 — Frontend shell, session transport, and CSRF

- **Binds:** FR-4, FR-6, Vue app, `internal/handler` middleware
- **Prevents:** two incompatible login/CSRF mechanisms between browser and API; token theft from localStorage
- **Rule:** The frontend is a Vue 3 + Vite + TypeScript multi-page app with **two HTML entries**: the public entry `index.html` (首页、项目/用户列表、文档/目录浏览、文件预览、关于、公开错误页) and admin entry `admin.html` (登录、个人工作台「我的管理」、系统管理「管理员对系统的管理」)。The public entry header shows a 管理 entry link that routes to the admin entry (`admin.html` / `/manage`), where logged-out users see login, normal users see 我的管理, and administrators can access both 我的管理 and 系统管理. Both entries are built by Vite into `web/dist/` (shared source/components, separate bundles/routers so anonymous pages never load admin code) and embedded in the Go binary. SPA route precedence/time mapping in AD-1: known public page paths serve `index.html`; `/manage/**` paths serve `admin.html` (history fallback). Browser authentication uses an HttpOnly, `SameSite=Lax` (Secure by default, configurable for plain HTTP) session cookie whose random session ID is stored hashed in SQLite and rotated on login; admin entry guards all routes behind login. Every cookie-authenticated write request must carry a matching `Origin` (or `Referer`) equal to `PUBLIC_URL` AND the header `X-Requested-With: XMLHttpRequest`; requests failing either are rejected 403. Administration is browser-session-only; there is no admin Bearer/API token mechanism (automation is out of scope). The frontend never stores credentials or session identifiers in `localStorage`/`sessionStorage`.

### AD-3 — Go package layout and dependency direction

- **Binds:** all Go code
- **Prevents:** business logic leaking into handlers; cyclic dependencies; divergent package layouts between spine and design
- **Rule:** New implementation lives at the repository root (`cmd/`, `internal/`, `web/`, `go.mod`, `config.example.yaml`); the legacy Node.js implementation is moved under `legacy/` on branch `rewrite-go-vue` and kept untouched for reference until cutover. Packages are flat: `cmd/gitage`, `internal/handler`, `internal/service`, `internal/store`, `internal/platform`, `internal/model` — no subpackages under these five. Domain code is organized as files within the flat package (e.g. `service/auth_local.go`, `service/deploy.go`, `platform/gitcli.go`, `platform/githost_gitea.go`). Allowed imports: `handler → service | model`; `service → store | platform | model`; `store | platform → model`; `model → standard library only`. `handler` never imports `store` or `platform` directly. No explicit port/adapter interfaces except the `auth.Provider` interface required for multiple login providers. Dependencies are concrete values constructed and wired in `cmd/gitage/main.go`.

### AD-4 — Content truth, derived cache, and deploy-window reads

- **Binds:** FR-1, FR-2, FR-6, `internal/store`, `internal/service`
- **Prevents:** two owners of project/branch facts; stale listings after filesystem changes; stale cache refill during deploy; accidental dependence on old `.cache`
- **Rule:** Content truth is `projects/<owner>/<repo>/<branch>/` containing deployed files plus `gitage.push.json` and `gitage.config.json` (legacy formats preserved). Scanning and serving exclude internal/non-content directories and entries: `.staging`, `#pending#`, `.git`, `data`, and any path outside the branch triple root. SQLite stores only operational metadata: admin accounts, auth identities, sessions, platform credentials, repository bindings, deploy tasks, audit logs, settings, and (when file info is indexed) the derived per-file metadata index keyed by branch commit. User/project/branch indexes, catalog/explorer trees, page config, file metadata, and previewType are derived in memory and rebuilt from `projects/` on startup; the file metadata index is rebuilt/backfilled from `repos/` git history and never overrides disk truth. File metadata follows `file_info.mode: off | lazy | indexed` (default `indexed`): `off` returns empty meta; `lazy` computes metadata on demand for requested visible/opened files via bounded batch API with cache; `indexed` incrementally updates the SQLite index from each deploy's new commits with one batched git log scan and does a bounded background initial backfill, falling back to `lazy` for uncovered files. The UI must surface recently-updated information clearly: directory/explorer and catalog show last-modified time and commit message (relative time + absolute tooltip), highlight recent updates (e.g. within 24h/7d), provide sort-by-updated and a project-level "最近更新" view; visible rows auto-load metadata in batches so users do not need to click each file. `.cache/` is never read or written; `#pending#` is never created. Every derived-cache entry carries a generation number; deploy success atomically increments the affected `fullName` generation and the global listing generation, and readers that observe a generation change discard and recompute rather than storing stale results.

### AD-5 — Deploy pipeline: persistent queue, serialization, and atomic publish

- **Binds:** FR-1, FR-6.1, `internal/service/deploy`, `internal/platform/gitcli`
- **Prevents:** concurrent pushes corrupting one worktree; losing the live version on copy failure; silent lost deployments after restart; shell injection; tokens leaking via URLs or argv
- **Rule (queue):** Every accepted webhook inserts a `deploy_task` row (`queued`) and returns immediately. An in-process worker processes tasks FIFO per `owner/repo` (all branches of one repo are serialized; different repos run concurrently up to `deploy.max_concurrent`). Tasks transition `queued → running → success | failed`; a `failed` task can be retried (`attempt+1`) via admin API. On process start, `running` tasks are reset to `queued` and resumed.
- **Rule (publish):** Each run updates the worktree at `repos/<owner>/<repo>/<branch>` via `git` CLI using `exec.Command` argument arrays and a sanitized environment (never shell strings). Git credentials are injected only through `GIT_ASKPASS`/environment variables, never in argv, URLs, `.git/config`, logs, or error messages; the clone URL is derived from the credential's `base_url` plus `owner/repo`, never from payload `clone_url`. After checkout, the worker writes `gitage.push.json` and copies the worktree to `projects/.staging/<task-id>/` applying `ignore` rules (slash-normalized doublestar globs relative to branch root, matching file or directory path; `.git` always excluded; `gitage.config.json` and `gitage.push.json` can never be excluded). Publish is an in-process read-write lock per `fullName`: writer takes the write lock, renames the current target to `.old`, renames staging to target, removes `.old`, invalidates caches, then releases; readers take the read lock. On failure the previous target is restored. On startup, any `.old` with missing target is restored and orphan staging directories are removed. Failed publishes leave the previous version served and record a sanitized error.

### AD-6 — Platform credentials, webhook secrets, and strict verification

- **Binds:** FR-1, FR-6.1, FR-6.2, `internal/service/platform`, `internal/service/webhook`
- **Prevents:** unauthenticated deploys; fail-open verification; duplicated hooks; inconsistent payload shapes across platforms; unverified clone targets
- **Rule (credentials):** Git platform access is modeled as `platform_credential` (platform enum `gitea | gogs | gitlab | github`, `base_url`, `auth_type` enum `token | basic`, optional `username`, encrypted secret holding either a personal access token or a password, name, owner_user_id) and `repository_binding` (credential id, owner, repo, branch, encrypted `webhook_secret`, hook URL, platform `webhook_id`, enabled, owner_user_id; unique `(credential_id, owner, repo)`). Credentials and bindings created by a normal user are owned by that user (`owner_user_id`), and only that user or an administrator may view, change, trigger deploys for, or delete them; admin/system-created credentials are system-owned. Users configure their own credentials and repository bindings; gitage.config.json is read-only in the UI. There is no global fixed Git username/password: each clone, config fetch, and hook API call resolves the credential bound to that repository; `auth_type=basic` exists only for platforms/instances that cannot use PAT clone auth and is entered explicitly by an operator (or opted into during migration), never as a built-in default. Secrets use versioned AES-256-GCM envelopes (`v1:<key_id>:<nonce>:<ciphertext>`) with AAD binding entity id and field; the master key is required fail-closed when any secret exists (`GITAGE_MASTER_KEY` or config). APIs return masked values only and logs never contain them.
- **Rule (registration):** Registering a repository generates a random secret and idempotently creates or updates the platform hook pointing to `<PUBLIC_URL>/hook/` (list existing hooks, match by URL, then create or update); deletion removes the platform hook when requested. Platform specifics: Gitea `POST /api/v1/repos/:owner/:repo/hooks`; Gogs `POST /api/v1/repos/:owner/:repo/hooks`; GitLab `POST /api/v4/projects/:id/hooks` with `push_events` and `tag_push_events`; GitHub `POST /repos/:owner/:repo/hooks` with `name:"web"` (Enterprise base URL includes `/api/v3`).
- **Rule (verification):** Verification is always strict and cannot be disabled by configuration. Incoming webhooks identify the platform from `X-Gitea-Event` / `X-Gogs-Event` / `X-Gitlab-Event` / `X-GitHub-Event` headers, resolve the `repository_binding` by owner/repo (and platform), and verify against the raw request body: Gitea `X-Gitea-Signature` = bare hex HMAC-SHA256; GitHub `X-Hub-Signature-256` = `sha256=<hex>` HMAC-SHA256; GitLab `X-Gitlab-Token` constant-time equality; Gogs query `secret` constant-time equality (query secrets are redacted from logs). Invalid/unknown signatures return 401/403 and never enqueue. Only `push` and tag-creation events are accepted: Gitea/Gogs `push`/`create`; GitLab `Push Hook`/`Tag Push Hook`; GitHub `push`/`create` with `ref_type=tag`. `X-*-Delivery` IDs are recorded for idempotent deduplication. Non-POST `/hook/` returns 405. Requests must be under a configured body-size limit; malformed payloads return 400. Branch/tag filtering applies against the repository config fetched via the platform credential at the pushed ref (or the last valid binding config), default branch `master`. Deploy payloads are normalized to the legacy Gitea-compatible push shape before writing `gitage.push.json` (raw payload retained in `deploy_task.payload_json`), so GitLab/GitHub events produce the same artifact contract.

### AD-7 — Authentication, authorization, and bootstrap

- **Binds:** FR-4, FR-6.3, `internal/handler` middleware, `internal/service/auth`
- **Prevents:** inconsistent permission checks; fail-open admin bootstrap; unauthenticated credential/deploy management; unsafe external identity linking
- **Rule:** Access is default-deny on `/api/v1`: only the explicit anonymous read allowlist (meta, project/user/project lists, branch config/push, tree/catalog, file read, deploy status, auth providers/login/callback) is public; every other `/api/v1` endpoint requires an authenticated principal (401 unauthenticated, 403 authenticated but disallowed). Principals have role `admin` or `user`: normal users access `/api/v1/me/**` to manage their own account, credentials, repository bindings, webhooks, deploy triggers/tasks; administrators access `/api/v1/admin/**` for system-wide users, all credentials/bindings, all deploy tasks, system config, and audit logs. Ownership follows creator (`owner_user_id`); admins can manage all. All authentication and management mutations (login/logout, user create/disable/reset-password/role change, credential/binding/hook/deploy actions, config changes) are recorded in an append-only `audit_log` table (actor, action, target, result, ip, created_at) accessible to administrators. Anonymous read-only applies to SPA pages and `/raw/**` (AD-1). No admin account is ever created with a hardcoded password: the operator runs `gitage init-admin` (or sets one-time bootstrap env vars at first start); while no admin exists, login endpoints return 503 and are unusable. Local auth uses argon2id/bcrypt hashes with login rate limiting. External providers (`oidc`, `oauth2`, `ldap`) implement a shared `auth.Provider` interface and are optional; OIDC validates state, nonce, PKCE, and ID-token signature/issuer/audience/expiry; LDAP escapes filters and requires StartTLS or `ldaps`; external identities bind by immutable subject in `auth_identity`, auto-provisioning only for configured allowed domains, and never auto-link to existing admins by email. Sessions are validated only in `service/auth`; handlers use middleware. No admin API/Bearer token exists.

### AD-8 — Preview routing: kkFileView for Office, native for the rest

- **Binds:** FR-3, FR-6.6, Vue file viewer, `internal/service/content`
- **Prevents:** divergent per-format handling; silent reliance on removed Node converters; broken kkFileView URL encoding
- **Rule:** Backend computes `previewType` with a single authoritative extension table, with values exactly: `office | pdf | image | svg | markdown | text | code | download`. `office` covers doc/docx/xls/xlsx/ppt/pptx/vsdx/xmind and similar Office containers; it is previewed exclusively via a sandboxed iframe to the external kkFileView service (`KK_FILE_VIEW` config). The preview URL uses the legacy-compatible encoding: **standard Base64 of the raw URL, then `encodeURIComponent`** (no URL-safe Base64 variant), and the iframe carries `sandbox` without `allow-same-origin`. If `KK_FILE_VIEW` is unset, `office` falls back to `download`. `pdf` uses a frontend PDF renderer against `/raw/...`; `image`/`svg` render natively; `markdown` (md/markdown) renders with markdown-it + highlight.js/shiki + mermaid with raw HTML disabled or sanitized; `text` (txt/text and similar) renders as Markdown only if it matches the legacy markdown heuristic, otherwise as preformatted text; `code` renders highlighted source; `download` offers a download link. The backend performs no Office-to-HTML conversion and does not depend on `emf2png`, mammoth, xlsx, or `docserver`. Catalog inclusion rules match legacy: `md/markdown/txt/text` plus previewable types, excluding hidden entries (leading `.`), `.assets`, `gitage.config.json`, `gitage.push.json`; explorer order is directories first, then files sorted case-insensitively by name.

### AD-9 — Configuration, secrets, migration, and implementation location

- **Binds:** FR-5.1, FR-6.4, `internal/platform/config`, CLI
- **Prevents:** re-introducing legacy config parsing or hardcoded credentials; two config formats coexisting; migration leaking plaintext secrets
- **Rule:** Runtime configuration is one YAML file (`--config` or `GITAGE_CONFIG`) with `GITAGE_` environment overrides and CLI flags for host/port. Legacy `config` KEY=VALUE files are never read at runtime. There is no webhook "verification mode" or disable switch (AD-6). Defaults contain no credentials; values include server host/port/public URL, paths (project/checkout/log/data/SQLite), log level, auth providers, `kkfileview_url`, deploy concurrency, and enable-file-info. `GITAGE_MASTER_KEY`/`security.master_key` is mandatory (fail-closed) when encrypted secrets exist or are to be created. `gitage migrate` imports a legacy installation: maps old config keys (excluding credentials and `PROJECT_ROOT_URL`), converts legacy `storage/tokens.json` entries into platform credential drafts written encrypted into SQLite, validates `projects/` artifacts and reports legacy anomalies (`#pending#`, embedded `.git`, multi-level branches), ignores `.cache/`, never prints plaintext tokens, and is idempotent. New code is developed at the repository root on branch `rewrite-go-vue`; the legacy Node.js tree is moved under `legacy/` and remains untouched for reference until cutover.

### AD-10 — API contract conventions and fixed DTO shapes

- **Binds:** FR-2, FR-4, FR-6, all `/api/v1` handlers and Vue API client
- **Prevents:** mismatched envelopes/field names between frontend and backend; leaked internal errors; divergent node/entity shapes
- **Rule:** `/api/v1` is RESTful with standard HTTP status codes. Success responses return the resource or list object directly. Errors always return JSON with an `error` object containing `code` from a fixed registry (e.g. `UNAUTHORIZED`, `FORBIDDEN`, `NOT_FOUND`, `VALIDATION_ERROR`, `CONFLICT`, `DEPLOYING`, `INTERNAL`), `message`, and optional `details`. List endpoints return `items`, `total`, `page`, `pageSize` with `page` (1-based) and `pageSize`. JSON field names are camelCase; timestamps are RFC3339 UTC strings; IDs are opaque strings; request bodies are JSON, bounded, with unknown fields rejected.
- **Rule (fixed shapes):** Repository addressing in API paths is always the three segments `:user/:project/:branchKey`. Project/branch item: `owner`, `repo`, `branch`, `branchKey`, `push` (normalized legacy payload object), `readme`, `updatedAt`. Tree node: `name`, `path` (slash-relative to branch root), `type` (`dir` | `file`), `ext`, `size`, `isImage`, `isSvg`, `previewType`, `meta`. Catalog node: directory `type:"dir"`, `name`, `children`, `meta`; file `type:"file"`, `name`, `ext`, `file` (URI-encoded relative path), `meta`. File meta: `user`, `date`, `message` (empty strings when disabled). Deploy status: `state` (`idle` | `queued` | `running`), optional `task` with `id`, `status`, `createdAt`, `startedAt`, `error`. `/api/v1/meta` returns at least `name`, `description`, `kkFileViewUrl`, `enableFileInfo`, `features`. Stored `gitage.push.json` payloads are returned verbatim (after normalization at deploy time, AD-6) without field renaming.

### AD-11 — Filesystem safety, encoding split, and file HTTP semantics

- **Binds:** FR-2.4, FR-2.5, FR-5.3, `internal/service/content`, `internal/platform/fs`, `/raw` and file API handlers
- **Prevents:** path traversal via prefixes, `..`, symlinks, or Windows path quirks; text mojibake regressions; conflicting raw/download/transcode semantics
- **Rule:** Every user-supplied path segment or relative path is validated: reject empty, absolute, drive-letter, backslash, `..`, `.` segments, NUL, Windows reserved names/ADS colons, and names not matching the segment pattern; resolve against the branch root and accept only if `filepath.Rel` yields a relative path without `..` and (after resolving symlinks/reparse points) the real path remains inside the real root. Only `projects/` artifacts are served; `repos/`, `data/`, `.git`, `.staging`, and `#pending#` are always denied. Dotfiles are denied on direct file access except `.assets/**` which may be served directly while remaining hidden from listings. `/raw` streams exact on-disk bytes with `Content-Length`, `X-Content-Type-Options: nosniff`, `ETag`, conditional GET, `Range` support, and `?download` `Content-Disposition`; for text MIME types the charset parameter reflects the detected original encoding without transcoding. The JSON `/api/v1/.../file` read endpoint decodes text (BOM → strictly valid UTF-8 → GB18030/GBK fallback) to UTF-8 strings and has no Range support. Both paths use the same validation and root-resolution service function.

### AD-12 — Logging, redaction, health, and lifecycle

- **Binds:** FR-5.2, FR-5.3, all services, `cmd/gitage`
- **Prevents:** unstructured/secret-leaking logs; ungraceful shutdown mid-deploy; unsanitized persisted errors
- **Rule:** Logging uses structured `log/slog` to stdout and a rotating file under the log directory; request logs include method, path without query secrets (redacting `secret`, `token`, `access_token`, and `Authorization`), status, and latency. Tokens, webhook secrets, passwords, cookies, and auth headers are never logged; `deploy_task.error` stores a sanitized error summary. The binary exposes `GET /healthz` (DB ping, writable dirs) and handles SIGINT/SIGTERM with graceful HTTP shutdown plus deploy-worker drain; interrupted tasks remain resumable per AD-5. SQLite runs with WAL, `busy_timeout`, and `foreign_keys=ON`, and assumes a single gitage process per database file (single-writer model documented for operators).

### AD-13 — Browser security and active content

- **Binds:** FR-2, FR-3, FR-4, Vue app, static/HTML/SVG/XML responses
- **Prevents:** same-origin script execution from uploaded artifacts stealing admin sessions; XSS through Markdown/mermaid or `v-html`; clickjacking of admin pages
- **Rule:** All responses carry `X-Content-Type-Options: nosniff`; admin SPA routes and the app shell carry `Content-Security-Policy` restricting scripts to self (inline styles allowed only as required by Element Plus), `frame-ancestors 'none'`, and `Referrer-Policy: same-origin`. Artifact responses for active content types (HTML, XHTML, SVG, XML) under `/raw` are served with `Content-Security-Policy: sandbox; default-src 'none'` and are never rendered inline in the app shell; frontend previews of HTML use a sandboxed iframe without `allow-same-origin`. Markdown rendering sets `html: false` or sanitizes output (DOMPurify) and mermaid output is sanitized before insertion; Vue templates never bind untrusted content with `v-html`. kkFileView iframes are sandboxed without same-origin privileges. CORS is disabled by default (same-origin SPA); any enabled origin is explicitly configured.

## Consistency Conventions

| Concern | Convention |
| --- | --- |
| Naming (Go packages, API, files) | Flat packages `handler`, `service`, `store`, `platform`, `model`; domain files inside each package; repository identity = path segments `owner/repo/branch`; JSON camelCase; error codes uppercase snake; artifact files keep legacy names |
| Data & formats | Timestamps RFC3339 UTC; IDs opaque strings; SQLite migrations embedded/versioned; `gitage.push.json` normalized to legacy Gitea-compatible shape at deploy and returned verbatim; `gitage.config.json` format unchanged; `projects/<owner>/<repo>/<branch>` layout unchanged (single-segment safe names) |
| State & cross-cutting | Mutations only in `service`; derived caches in-memory with generation invalidation; secrets encrypted AES-GCM with versioned envelope and AAD; errors mapped in handler to AD-10 envelope; request validation rejects unknown fields; API version prefix `/api/v1`; deploy work serialized per `owner/repo`; file serving serialized with publish via per-fullName RW lock |
| Frontend | Vue 3 + Vite + TS + Pinia + Vue Router history + Element Plus; legacy page paths; centralized API client with error-envelope handling; no WET or server-rendered templates; no localStorage secrets; sandboxed preview iframes |

## Stack

| Name | Version |
| --- | --- |
| Go | 1.26.3 (verified local toolchain) |
| Node.js | 22.23.5 (verified local; >=22.13 required) |
| Yarn | 1.22.22 (verified local) |
| Git CLI | 2.52.0 (verified local; runtime dependency) |
| Gin (`github.com/gin-gonic/gin`) | v1.x latest resolved via internal Go proxy at scaffold |
| SQLite driver (`modernc.org/sqlite`) | v1.x latest resolved via internal Go proxy at scaffold |
| Vue | 3.5.x |
| Vite | 8.4.4 (verified in internal npm registry) |
| TypeScript | 7.0.2 (verified in internal npm registry) |
| Pinia | 4.1.1 (verified in internal npm registry) |
| Vue Router | 5.7.2 (verified in internal npm registry) |
| Element Plus | 2.x latest in internal npm registry at scaffold |
| markdown-it | 15.1.0 (verified in internal npm registry) |
| highlight.js / shiki | highlight.js 11.x (or shiki latest) resolved at scaffold |
| mermaid | 13.0.0 (verified in internal npm registry) |
| pdfjs-dist | 6.5.438 (verified in internal npm registry) |
| `gopkg.in/yaml.v3` | v3 latest via internal Go proxy at scaffold |
| `gopkg.in/natefinch/lumberjack.v2` | v2 latest via internal Go proxy at scaffold |
| `golang.org/x/oauth2`, `github.com/coreos/go-oidc/v3`, `github.com/go-ldap/ldap/v3` | latest via internal Go proxy at scaffold |
| `golang.org/x/crypto`, `golang.org/x/text`, `github.com/bmatcuk/doublestar/v4` | latest via internal Go proxy at scaffold |
| kkFileView | external service at `KK_FILE_VIEW` (verified reachable locally) |

## Structural Seed

```text
gitage/                  # repo root; new implementation lives here (branch rewrite-go-vue)
  legacy/                # old Node.js implementation moved here untouched (app/, web/, tools/, package.json, ...)
  cmd/gitage/            # main, migrate, init-admin subcommands, wiring
  internal/
    handler/             # Gin routes, middleware (auth, CSRF, request log), SPA fallback, webhook, raw
    service/             # auth_*.go, platform*.go, webhook.go, deploy.go, content*.go, preview.go, admin.go
    store/               # SQLite migrations/repos (users, sessions, credentials, bindings, deploy_tasks), cache.go
    platform/            # gitcli.go, fs.go, encoding.go, githost_*.go, config.go, logging.go
    model/               # shared entities, DTOs, error codes
  web/                   # Vue 3 + Vite + TS source (multi-page)
    index.html           # public entry: home, lists, docs, explorer, preview, about
    admin.html           # admin entry: login, manage credentials/repos/hooks/deploys/config
    embed.go             # //go:embed all:dist
    src/
      entries/           # public.ts, admin.ts (separate routers/stores per entry)
      views/             # public views + admin views
      components/        # CatalogTree, MarkdownView, FilePreview, ExplorerList, ...
      router/            # public router (legacy page paths) + admin router (/manage/**)
      stores/            # Pinia
      api/               # typed API client
  config.example.yaml
  Dockerfile
  docker-compose.yml     # gitage + optional kkFileView sidecar
  data/                  # runtime SQLite (gitignored)
```

### Core entities

```mermaid
erDiagram
  PLATFORM_CREDENTIAL ||--o{ REPOSITORY_BINDING : provides
  REPOSITORY_BINDING ||--o{ DEPLOY_TASK : receives
  ADMIN_USER ||--o{ SESSION : owns
  ADMIN_USER ||--o{ AUTH_IDENTITY : links
  REPOSITORY_BINDING {
    string id
    string credential_id
    string owner
    string repo
    string branch
    string webhook_secret_enc
    string hook_url
    string webhook_id
    bool enabled
  }
  DEPLOY_TASK {
    string id
    string repository_binding_id
    string event
    string ref
    string branch
    string commit_after
    string status
    string error
    string payload_json
    timestamp created_at
    timestamp finished_at
  }
  PLATFORM_CREDENTIAL {
    string id
    string platform
    string base_url
    string auth_type
    string username
    string secret_enc
    string name
    string owner_user_id
  }
  ADMIN_USER {
    string id
    string username
    string password_hash
    string role
    bool enabled
  }
  AUDIT_LOG {
    string id
    string actor_user_id
    string action
    string target
    string result
    string ip
    timestamp created_at
  }
  SESSION {
    string id_hash
    string user_id
    timestamp expires_at
  }
  AUTH_IDENTITY {
    string id
    string user_id
    string provider
    string subject
  }
```

### Deployment flow

```mermaid
sequenceDiagram
  participant GitHost as Git platform
  participant Hook as POST /hook/
  participant Svc as service/webhook + deploy
  participant DB as SQLite
  participant Git as git CLI
  participant FS as projects/ + repos/
  GitHost->>Hook: webhook event + signature
  Hook->>Svc: verify raw body against binding secret
  Svc->>DB: dedupe delivery, insert deploy_task queued
  Svc-->>Hook: 200 OK
  Hook-->>GitHost: 200 OK
  loop worker (FIFO per owner/repo)
    Svc->>DB: claim task -> running
    Svc->>Git: clone/fetch/reset via exec.Command args + GIT_ASKPASS env
    Svc->>FS: write normalized gitage.push.json, build staging with ignore rules
    Svc->>FS: write lock: swap target with staging, remove old
    Svc->>Svc: bump generations, invalidate derived caches
    Svc->>DB: mark success (or failed with sanitized error; old target intact)
  end
```

## Capability → Architecture Map

| Capability / Area | Lives in | Governed by |
| --- | --- | --- |
| FR-1 Webhook deployment | `handler/webhook.go`, `service/webhook.go`, `service/deploy.go`, `platform/gitcli.go` | AD-1, AD-4, AD-5, AD-6, AD-12 |
| FR-2 Site/project content | `handler` API/raw, `service/content*.go`, `store/cache.go`, Vue views | AD-1, AD-2, AD-4, AD-10, AD-11, AD-13 |
| FR-3 Document preview | Vue `FilePreview`, `service/preview.go`, kkFileView | AD-1, AD-8, AD-11, AD-13 |
| FR-4 Management/API | `handler` admin/auth, `service/admin.go`, `service/auth_*.go`, Vue Manage views | AD-2, AD-7, AD-10, AD-12, AD-13 |
| FR-5 System/ops/config | `platform/config.go`, `platform/logging.go`, `cmd/gitage` | AD-9, AD-12 |
| FR-6 Platform credentials, auth, migration | `service/platform*.go`, `service/auth_*.go`, `cmd/gitage` migrate/init-admin, `store` | AD-5, AD-6, AD-7, AD-9 |

## Deferred

- Exact endpoint list, query parameters, and full response schema beyond the fixed shapes in AD-10 (owned by OpenAPI contract and API implementation at build time).
- SQLite column details, indexes, and migration file naming beyond the entities shown here (owned by `internal/store` at build time).
- UI visual design system, component breakdown, and page layout details (owned by Vue implementation and UX).
- Metrics/tracing exporters beyond slog logging; revisit when operations needs them.
- kkFileView deployment topology (shared service vs compose sidecar) and network/ACL configuration; revisit at environment setup.
- TLS termination and reverse proxy deployment details; revisit at ops setup.
- Full-text search across repositories; out of scope for initial rewrite.
- Periodic secret-reencryption/key-rotation CLI; the envelope reserves `key_id` for it.
