import { apiDelete, apiGet, apiPatch, apiPost, apiPut } from './client'
import type {
  AdminSessionItem,
  AuditLog,
  AuthProvidersResponse,
  Binding,
  BranchOverview,
  CatalogNode,
  Credential,
  CredentialBranch,
  CredentialBranchesResponse,
  CredentialRepo,
  CredentialReposResponse,
  DeployStatus,
  DeployTask,
  FileContentResponse,
  FileMeta,
  HealthResponse,
  LogTailResponse,
  ListResponse,
  MetaInfo,
  MetaItem,
  ProjectItem,
  RecentItem,
  RegisterInput,
  SearchResult,
  SetupStatus,
  TreeNode,
  User,
  UserOption,
  BindingVisibility,
  Visibility,
} from '@/types'

// Public
export const getMeta = () => apiGet<MetaInfo>('/meta')
export const listProjects = (params: { user?: string; page?: number; pageSize?: number; sort?: string }) =>
  apiGet<ListResponse<ProjectItem>>('/projects', params)
export const listUserProjects = (user: string, params: { page?: number; pageSize?: number }) =>
  apiGet<ListResponse<ProjectItem>>(`/users/${encodeURIComponent(user)}/projects`, params)
export const getOverview = (owner: string, repo: string, branchKey: string) =>
  apiGet<BranchOverview>(`/projects/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}/${encodeURIComponent(branchKey)}`)
export const getTree = (owner: string, repo: string, branchKey: string, path = '') =>
  apiGet<{ path: string; items: TreeNode[] }>(`/projects/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}/${encodeURIComponent(branchKey)}/tree`, { path })
export const getCatalog = (owner: string, repo: string, branchKey: string) =>
  apiGet<{ items: CatalogNode[] }>(`/projects/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}/${encodeURIComponent(branchKey)}/catalog`)
export const readFile = (owner: string, repo: string, branchKey: string, path: string) =>
  apiGet<FileContentResponse>(`/projects/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}/${encodeURIComponent(branchKey)}/file`, { path })
export const getFileMeta = (owner: string, repo: string, branchKey: string, paths: string[]) =>
  apiGet<{ items: MetaItem[] }>(`/projects/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}/${encodeURIComponent(branchKey)}/file-meta`, { paths: paths.join(',') })
export const getDeployStatus = (owner: string, repo: string, branchKey: string) =>
  apiGet<DeployStatus>(`/projects/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}/${encodeURIComponent(branchKey)}/deploy-status`)
export const getRecentUpdates = (owner: string, repo: string, branchKey: string, limit = 50) =>
  apiGet<{ items: RecentItem[] }>(`/projects/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}/${encodeURIComponent(branchKey)}/recent-updates`, { limit })
export const searchFiles = (owner: string, repo: string, branchKey: string, q: string, limit = 50) =>
  apiGet<SearchResult>(`/projects/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}/${encodeURIComponent(branchKey)}/search`, { q, limit })

// Auth
export const getAuthProviders = () => apiGet<AuthProvidersResponse>('/auth/providers')
export const getSetupStatus = () => apiGet<SetupStatus>('/setup/status')
export const setupInit = (data: RegisterInput) => apiPost<{ user: User }>('/setup/init', data)
export const registerLocal = (data: RegisterInput) => apiPost<{ user: User; pendingApproval?: boolean }>('/auth/register', data)
export const loginLocal = (username: string, password: string) => apiPost<{ user: User }>('/auth/login', { username, password })
export const loginLdap = (username: string, password: string) => apiPost<{ user: User }>('/auth/login/ldap', { username, password })
export const logoutApi = () => apiPost<void>('/auth/logout')
export const getMe = () => apiGet<{ user: User }>('/auth/me')
export const searchUsers = (q: string) => apiGet<{ items: UserOption[] }>('/users/search', { q })

// Profile
export const updateProfile = (data: { displayName?: string; email?: string }) => apiPatch<{ user: User }>('/me/profile', data)
export const changePassword = (currentPassword: string, newPassword: string) => apiPut<void>('/me/password', { currentPassword, newPassword })
export interface SessionItem {
  id: string
  current: boolean
  createdAt: string
  expiresAt: string
  userAgent: string
  ip: string
}
export const listSessions = () => apiGet<{ items: SessionItem[] }>('/me/sessions')
export const deleteSession = (id: string) => apiDelete<void>(`/me/sessions/${encodeURIComponent(id)}`)
export const deleteIdentity = (id: string) => apiDelete<void>(`/me/identities/${encodeURIComponent(id)}`)

// Scoped resources: scope 'me' or 'admin'
export type Scope = 'me' | 'admin'
const scopeBase = (scope: Scope) => (scope === 'admin' ? '/admin' : '/me')

export interface CredentialInput {
  platform?: string
  baseUrl?: string
  authType?: string
  username?: string
  name?: string
  secret?: string
}
export const listCredentials = (scope: Scope) => apiGet<{ items: Credential[]; total: number }>(`${scopeBase(scope)}/credentials`)
export const createCredential = (scope: Scope, data: CredentialInput) => apiPost<Credential>(`${scopeBase(scope)}/credentials`, data)
export const updateCredential = (scope: Scope, id: string, data: CredentialInput) =>
  apiPut<Credential>(`${scopeBase(scope)}/credentials/${encodeURIComponent(id)}`, data)
export const deleteCredential = (scope: Scope, id: string) => apiDelete<void>(`${scopeBase(scope)}/credentials/${encodeURIComponent(id)}`)
export const testCredential = (scope: Scope, id: string) =>
  apiPost<{ ok: boolean; message: string; username?: string }>(`${scopeBase(scope)}/credentials/${encodeURIComponent(id)}/test`)
export const listCredentialRepos = (scope: Scope, id: string) =>
  apiGet<CredentialReposResponse>(`${scopeBase(scope)}/credentials/${encodeURIComponent(id)}/repos`)
export const listCredentialBranches = (scope: Scope, id: string, owner: string, repo: string) =>
  apiGet<CredentialBranchesResponse>(`${scopeBase(scope)}/credentials/${encodeURIComponent(id)}/branches`, { owner, repo })

export interface BindingInput {
  credentialId: string
  owner: string
  repo: string
  branch: string
  registerHook?: boolean
  visibility?: Visibility
  autoDeploy?: boolean
}
export const listBindings = (scope: Scope, params?: { owner?: string; repo?: string }) =>
  apiGet<{ items: Binding[]; total: number }>(`${scopeBase(scope)}/repositories`, params)
export const createBinding = (scope: Scope, data: BindingInput) => apiPost<Binding>(`${scopeBase(scope)}/repositories`, data)
export const updateBinding = (
  scope: Scope,
  id: string,
  data: { credentialId?: string; branch?: string; enabled?: boolean; visibility?: Visibility; autoDeploy?: boolean },
) => apiPut<Binding>(`${scopeBase(scope)}/repositories/${encodeURIComponent(id)}`, data)
export const getBindingVisibility = (scope: Scope, id: string) =>
  apiGet<BindingVisibility>(`${scopeBase(scope)}/repositories/${encodeURIComponent(id)}/visibility`)
export const setBindingVisibility = (
  scope: Scope,
  id: string,
  data: { visibility: Visibility; userIds?: string[]; usernames?: string[] },
) => apiPut<BindingVisibility>(`${scopeBase(scope)}/repositories/${encodeURIComponent(id)}/visibility`, data)
export const deleteBinding = (scope: Scope, id: string, deleteHook: boolean) =>
  apiDelete<void>(`${scopeBase(scope)}/repositories/${encodeURIComponent(id)}`, { deleteHook })
export const registerHook = (scope: Scope, id: string) =>
  apiPost<Binding>(`${scopeBase(scope)}/repositories/${encodeURIComponent(id)}/hook`)
export const deleteHook = (scope: Scope, id: string) => apiDelete<Binding>(`${scopeBase(scope)}/repositories/${encodeURIComponent(id)}/hook`)
export const deployBinding = (scope: Scope, id: string) =>
  apiPost<{ task: DeployTask }>(`${scopeBase(scope)}/repositories/${encodeURIComponent(id)}/deploy`)
export const getBindingConfig = (scope: Scope, id: string) =>
  apiGet<{ config: Record<string, unknown>; raw: string; source: string; parseError?: string }>(`${scopeBase(scope)}/repositories/${encodeURIComponent(id)}/config`)

export const listDeployTasks = (scope: Scope, params: { status?: string; owner?: string; repo?: string; page?: number; pageSize?: number }) =>
  apiGet<ListResponse<DeployTask>>(`${scopeBase(scope)}/deploy-tasks`, params)
export const retryDeployTask = (scope: Scope, id: string) =>
  apiPost<{ task: DeployTask }>(`${scopeBase(scope)}/deploy-tasks/${encodeURIComponent(id)}/retry`)

// Admin
export const adminListUsers = (params: { q?: string; status?: string; trusted?: string; page?: number; pageSize?: number }) =>
  apiGet<ListResponse<User>>('/admin/users', params)
export const adminCreateUser = (data: { username: string; password: string; displayName?: string; email?: string; role?: string; trusted?: boolean }) =>
  apiPost<User>('/admin/users', data)
export const adminUpdateUser = (id: string, data: { displayName?: string; email?: string; role?: string; enabled?: boolean; trusted?: boolean }) =>
  apiPatch<User>(`/admin/users/${encodeURIComponent(id)}`, data)
export const adminApproveUser = (id: string) => apiPost<User>(`/admin/users/${encodeURIComponent(id)}/approve`)
export const adminToggleCredential = (id: string, enabled: boolean) =>
  apiPost<Credential>(`/admin/credentials/${encodeURIComponent(id)}/toggle`, { enabled })
export const adminTransferBinding = (id: string, data: { username?: string; userId?: string }) =>
  apiPost<Binding>(`/admin/repositories/${encodeURIComponent(id)}/transfer`, data)
export const adminListSessions = (params?: { userId?: string }) =>
  apiGet<{ items: AdminSessionItem[]; total: number }>('/admin/sessions', params)
export const adminListUserSessions = (userId: string) =>
  apiGet<{ items: AdminSessionItem[]; total: number }>(`/admin/users/${encodeURIComponent(userId)}/sessions`)
export const adminRevokeSession = (id: string) => apiDelete<void>(`/admin/sessions/${encodeURIComponent(id)}`)
export const adminRevokeUserSessions = (userId: string) =>
  apiDelete<{ revoked: number }>(`/admin/users/${encodeURIComponent(userId)}/sessions`)
export const adminDeleteUser = (id: string) => apiDelete<void>(`/admin/users/${encodeURIComponent(id)}`)
export const adminResetPassword = (id: string, newPassword: string) =>
  apiPost<void>(`/admin/users/${encodeURIComponent(id)}/reset-password`, { newPassword })
export const adminToggleUser = (id: string) => apiPost<User>(`/admin/users/${encodeURIComponent(id)}/toggle`)
export const adminGetConfig = () => apiGet<Record<string, any>>('/admin/config')
export const adminPatchConfig = (patch: Record<string, unknown>) => apiPatch<Record<string, any>>('/admin/config', patch)
export const adminListAudit = (params: { action?: string; actor?: string; result?: string; from?: string; to?: string; page?: number; pageSize?: number }) =>
  apiGet<ListResponse<AuditLog>>('/admin/audit-logs', params)
export interface AuditExportResponse {
  items: AuditLog[]
  total: number
  matchedTotal: number
  limit: number
  truncated: boolean
}
export const adminExportAudit = (params: { action?: string; actor?: string; result?: string; from?: string; to?: string }) =>
  apiGet<AuditExportResponse>('/admin/audit-logs/export', params)
export const adminHealth = () => apiGet<HealthResponse>('/admin/health')
export const adminRebuildCache = () => apiPost<Record<string, any>>('/admin/cache/rebuild')
export const adminTailLogs = (params: { file?: 'main' | 'access'; lines?: number }) =>
  apiGet<LogTailResponse>('/admin/logs/tail', params)

export type { FileMeta }
