# Gitage 数据模型与 SQLite Schema

驱动：`modernc.org/sqlite`（纯 Go）；DSN 开启 `WAL`、`foreign_keys=ON`、`busy_timeout=5000`；单进程单写者；启动自动执行内嵌版本化迁移（`schema_migrations(version INTEGER PRIMARY KEY, applied_at TEXT)`）。

> 设计补充修订（对应阶段 1 评审 R1-3/R1-4）：`repository_binding` 唯一键为 `(credential_id, owner, repo, branch)`；`file_meta_index`/`file_index_state` 以内容三元组 `(owner, repo, branch_key)` 为键，不依赖 binding 生命周期。

## 1. DDL

```sql
CREATE TABLE admin_user (
  id TEXT PRIMARY KEY,
  username TEXT NOT NULL UNIQUE COLLATE NOCASE,
  password_hash TEXT NOT NULL DEFAULT '',
  display_name TEXT NOT NULL DEFAULT '',
  email TEXT NOT NULL DEFAULT '',
  role TEXT NOT NULL DEFAULT 'user' CHECK (role IN ('admin','user')),
  enabled INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE auth_identity (
  id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL REFERENCES admin_user(id) ON DELETE CASCADE,
  provider TEXT NOT NULL CHECK (provider IN ('oidc','oauth2','ldap')),
  subject TEXT NOT NULL,
  email TEXT NOT NULL DEFAULT '',
  display_name TEXT NOT NULL DEFAULT '',
  raw_json TEXT NOT NULL DEFAULT '{}',
  created_at TEXT NOT NULL,
  UNIQUE (provider, subject)
);
CREATE INDEX idx_auth_identity_user ON auth_identity(user_id);

CREATE TABLE session (
  id_hash TEXT PRIMARY KEY,
  user_id TEXT NOT NULL REFERENCES admin_user(id) ON DELETE CASCADE,
  expires_at TEXT NOT NULL,
  created_at TEXT NOT NULL,
  user_agent TEXT NOT NULL DEFAULT '',
  ip TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_session_user ON session(user_id);

CREATE TABLE platform_credential (
  id TEXT PRIMARY KEY,
  platform TEXT NOT NULL CHECK (platform IN ('gitea','gogs','gitlab','github')),
  base_url TEXT NOT NULL,
  auth_type TEXT NOT NULL DEFAULT 'token' CHECK (auth_type IN ('token','basic')),
  username TEXT NOT NULL DEFAULT '',
  secret_enc TEXT NOT NULL,
  name TEXT NOT NULL,
  owner_user_id TEXT REFERENCES admin_user(id) ON DELETE SET NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE (platform, base_url, name)
);
CREATE INDEX idx_credential_owner ON platform_credential(owner_user_id);

CREATE TABLE repository_binding (
  id TEXT PRIMARY KEY,
  credential_id TEXT NOT NULL REFERENCES platform_credential(id) ON DELETE RESTRICT,
  owner TEXT NOT NULL,
  repo TEXT NOT NULL,
  branch TEXT NOT NULL,
  branch_key TEXT NOT NULL,
  webhook_secret_enc TEXT NOT NULL DEFAULT '',
  hook_url TEXT NOT NULL DEFAULT '',
  webhook_id TEXT NOT NULL DEFAULT '',
  enabled INTEGER NOT NULL DEFAULT 1,
  owner_user_id TEXT REFERENCES admin_user(id) ON DELETE SET NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE (credential_id, owner, repo, branch)
);
CREATE INDEX idx_binding_repo ON repository_binding(owner, repo);
CREATE INDEX idx_binding_owner ON repository_binding(owner_user_id);

CREATE TABLE deploy_task (
  id TEXT PRIMARY KEY,
  repository_binding_id TEXT NOT NULL REFERENCES repository_binding(id) ON DELETE CASCADE,
  delivery_id TEXT NOT NULL DEFAULT '',
  event TEXT NOT NULL DEFAULT '',
  ref TEXT NOT NULL DEFAULT '',
  branch TEXT NOT NULL DEFAULT '',
  commit_before TEXT NOT NULL DEFAULT '',
  commit_after TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','running','success','failed')),
  error TEXT NOT NULL DEFAULT '',
  attempt INTEGER NOT NULL DEFAULT 0,
  payload_json TEXT NOT NULL DEFAULT '{}',
  push_json TEXT NOT NULL DEFAULT '{}',
  created_at TEXT NOT NULL,
  started_at TEXT NOT NULL DEFAULT '',
  finished_at TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX idx_deploy_dedupe ON deploy_task(repository_binding_id, delivery_id) WHERE delivery_id <> '';
CREATE INDEX idx_deploy_status ON deploy_task(status, created_at);
CREATE INDEX idx_deploy_binding ON deploy_task(repository_binding_id, created_at);

CREATE TABLE audit_log (
  id TEXT PRIMARY KEY,
  actor_user_id TEXT NOT NULL DEFAULT '',
  actor_username TEXT NOT NULL DEFAULT '',
  action TEXT NOT NULL,
  target TEXT NOT NULL DEFAULT '',
  result TEXT NOT NULL DEFAULT 'success',
  ip TEXT NOT NULL DEFAULT '',
  detail TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);
CREATE INDEX idx_audit_created ON audit_log(created_at);
CREATE INDEX idx_audit_action ON audit_log(action);

CREATE TABLE settings (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE file_meta_index (
  owner TEXT NOT NULL,
  repo TEXT NOT NULL,
  branch_key TEXT NOT NULL,
  path TEXT NOT NULL,
  commit_hash TEXT NOT NULL,
  author TEXT NOT NULL DEFAULT '',
  date TEXT NOT NULL DEFAULT '',
  message TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (owner, repo, branch_key, path)
);
CREATE INDEX idx_file_meta_date ON file_meta_index(owner, repo, branch_key, date);

CREATE TABLE file_index_state (
  owner TEXT NOT NULL,
  repo TEXT NOT NULL,
  branch_key TEXT NOT NULL,
  last_indexed_commit TEXT NOT NULL DEFAULT '',
  indexed_at TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'idle',
  PRIMARY KEY (owner, repo, branch_key)
);
```

## 2. 加密信封

- 字段：`platform_credential.secret_enc`、`repository_binding.webhook_secret_enc`。
- 格式：`v1:<key_id>:<base64url(nonce 12B)>:<base64url(ciphertext)>`。
- 算法：AES-256-GCM；AAD = `<entity-id>|<field-name>`（字段名 `secret` 或 `webhook_secret`）。
- 主密钥来源：`GITAGE_MASTER_KEY`（优先）→ `GITAGE_SECURITY_MASTER_KEY` → `config security.master_key`。解析：64 位 hex / 标准或 URL base64 32 字节 / 其他非空字符串经 SHA-256 派生；`key_id` = 密钥 SHA-256 前 8 位 hex。
- fail-closed：需要加解密时主密钥为空 → 返回错误（创建/更新凭据、Hook 注册、webhook 验签均失败）；启动时若存在密文且主密钥为空，记录错误并拒绝提供服务（fail-closed），`gitage migrate` 同样报错退出。无密文且无主密钥可启动（仅只读/无凭据模式），但创建凭据时返回 412。

## 3. 标识与归属

- ID：`crypto/rand` 16 字节 → `base32` 小写无填充（或 hex 32）不透明串，带前缀便于排查：`usr_`, `ses_`, `cred_`, `bind_`, `task_`, `aud_`。
- 归属：`owner_user_id` 为创建者；管理员创建的资源仍记管理员 id，但管理员可管理全部；普通用户仅可管理 `owner_user_id = 当前用户` 的凭据与绑定（其任务通过 binding 归属）。
- 会话 id：随机 32 字节 base64url；DB 存 `sha256(id)` hex；API 返回的会话列表 `id` 为 `sha256` 前 16 位十六进制（不可用于恢复完整 id）。

## 4. 真值边界

- 内容真值只在 `projects/<owner>/<repo>/<branchKey>/`；SQLite 中的 `file_meta_index` 为派生索引，可随时清空重建。
- 不存 `#pending#`、不读写 `.cache/`。
