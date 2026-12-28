# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

Gitage is a Git-driven static site and documentation server: it checks out repositories on webhooks, publishes static content atomically, and serves documentation, directory browsing, file previews, and an admin console.

This branch is the Go + Vue 3 rewrite:

- Backend: Go + Gin + SQLite (`modernc.org/sqlite`), system `git` CLI for deployments
- Frontend: Vue 3 + Vite + TypeScript + Pinia + Vue Router + Element Plus (two entries: `index.html` public site, `admin.html` console), embedded into the binary via `web/embed.go`

See `README.md` for the full feature list, configuration, API summary, and migration notes; design artifacts live under `_bmad-output/`.

## Architecture Overview

### Backend (`cmd/gitage/`, `internal/`)

- `cmd/gitage/`: CLI entry points — default `gitage [--config config.yaml]` starts the server (there is no `serve` subcommand; passing `serve` makes `flag.Parse` stop at the first non-flag arg and silently ignore later flags such as `--config`), `init-admin`, `migrate`, `version`, `__askpass` (git askpass helper)
- `internal/handler/`: Gin router, middleware (CSRF, auth, request log), raw file serving, webhooks, REST API handlers, SPA fallback
- `internal/service/`: domain services — auth & external providers, platform credentials/bindings/hooks, webhook verification & normalization, deploy queue/publish pipeline, content indexing/serving, admin/user/config management
- `internal/store/`: SQLite schema migrations, repositories, generation-based LRU cache
- `internal/platform/`: config loading, structured logging, AES-256-GCM secret box, filesystem safety (`SafeJoin`, atomic writes, ignore copying), git CLI runner, git host API clients, metrics
- `internal/model/`: entities, DTOs, error envelope/codes, branchKey encoding (stdlib only)

### Frontend (`web/src/`)

- `entries/`: `public.ts` and `admin.ts` mount points
- `views/public/` and `views/admin/`: page components; `components/`, `api/`, `router/`, `stores/`, `utils/`, `styles/`
- `web/dist/` is the built output embedded by `web/embed.go`. Do not hand-edit it; regenerate with `cd web && pnpm build` when shipping frontend changes (it is excluded from review-only changes in this workspace).
- Dependency manager: pnpm is the canonical package manager (`web/pnpm-lock.yaml`, `e2e/pnpm-lock.yaml`, lockfileVersion 9.0; `build.sh`/`build.ps1` run `pnpm run build`). Both `web/` and `e2e/` still contain legacy `yarn.lock` files, and the Dockerfile web-build stage currently still uses yarn (`yarn install --frozen-lockfile` / `yarn build`).

### Runtime directories

`projects/` (published content truth), `repos/` (git worktrees), `data/` (SQLite DB), `logs/` — configured via `config.yaml` (all configuration lives in this file; no env-var overrides).

## Key Conventions

- URL compatibility: `/projects/:user/:project/:branchKey/...` pages, `/raw/:user/:project/:branchKey/*`, `POST /hook/`; new APIs under `/api/v1`. `owner`/`repo`/`branchKey` path segments use RFC 3986 percent-encoding (UTF-8, uppercase hex) as the canonical form: `branchKey` is the encoded branch name (`feature/x` → `feature%2Fx`), GitLab subgroup owner is a single encoded segment (`group/sub` → `group%2Fsub`); decoded once server-side, frontend must not double-encode. Literal `~` and `%` are not allowed in branch names (`internal/model/branch.go`).
- State-changing `/api/*` requests require `X-Requested-With: XMLHttpRequest` plus a valid `Origin`/`Referer`.
- Credentials and webhook secrets are encrypted with AES-256-GCM (`v1:<key_id>:<nonce>:<ciphertext>` with AAD) and never logged or placed in argv/URLs; git auth is injected through `GIT_ASKPASS` env vars.
- Content access always goes through `platform.SafeJoin` / `ValidateContentRelPath`; branch content config `path`/`index` are branch-relative and validated.
- Deployments are serialized per `owner/repo` via a persistent SQLite queue; publishing swaps a staging directory into place under a per-branch write lock; failures keep the previous version.
- Repository content config (`gitage.config.*`): JSON / YAML / TOML with the same fields `{ "type": "markdown", "path": "docs", "index": "index.html", "tag": true, "branch": "master", "ignore": [...] }`. Candidate files in fixed priority: `gitage.config.json` → `.yml` → `.yaml` → `.toml` (highest existing wins; parse failure falls back to `DefaultBranchConfig()` and is logged, 1 MiB limit, unknown fields ignored, strict field types). Parsing lives in `service.ParseBranchConfig` (JSON compat) / `ParseBranchConfigNamed` / `ReadBranchConfigDir` / `fetchBranchConfigFromHost`; `gitage.push.json` stays JSON-only.

## Development Commands

```bash
# Backend
go vet ./...
go test ./... -count=1
go run ./cmd/gitage --config config.yaml
go build -o gitage ./cmd/gitage

# Build scripts: frontend build + cross-compile windows/amd64 and linux/amd64 into dist/
# VERSION defaults to yy.MM.DD and is injected via -ldflags "-X main.Version=$VERSION"; SKIP_WEB=1 skips the frontend build
./build.sh          # or .\build.ps1 on Windows
./dist/gitage-windows-amd64.exe version   # prints "gitage <version>" (manual go build prints "gitage dev")

# Frontend (use pnpm; Dockerfile web-build stage still uses yarn for now)
cd web
pnpm install
pnpm type-check
pnpm build
pnpm dev    # only one dev server at a time; proxies /api /raw /hook /healthz to 127.0.0.1:1997

# E2E (Playwright, uses system Chrome via channel: 'chrome'; no Edge fallback)
cd e2e && pnpm install && pnpm test
```

## Important Notes

- Runtime data (`projects/`, `repos/`, `data/`, `logs/`) is not source code.
- Never commit real credentials or weak default master keys; `security.master_key` in `config.yaml` is required to write encrypted credentials (fail-closed).
- `web/dist/` and `_bmad-output/` are reference/build artifacts; avoid editing them in code changes.
