export type UserRole = 'admin' | 'user' | 'auditor'

export interface User {
  id: string
  username: string
  displayName: string
  email: string
  role: UserRole
  enabled: boolean
  selfRegistered?: boolean
  trusted: boolean
  pendingApproval?: boolean
  external?: boolean
  provider?: string
  createdAt: string
  updatedAt: string
  identities?: AuthIdentity[]
}

export interface AuthIdentity {
  id: string
  provider: string
  subject: string
  email: string
  displayName: string
  createdAt: string
}

export interface PasswordPolicy {
  minLength: number
  requireUpper: boolean
  requireLower: boolean
  requireDigit: boolean
  requireSymbol: boolean
}

export interface MetaInfo {
  name: string
  description: string
  kkFileViewUrl: string
  enableFileInfo: boolean
  fileInfoMode: 'off' | 'lazy' | 'indexed'
  features: Record<string, unknown>
  version: string
  timezone?: string
  allowDownload?: boolean
  allowAnonymous?: boolean
  maintenanceMode?: boolean
  maintenanceMessage?: string
  announcement?: string
  passwordPolicy?: PasswordPolicy
}

export interface FileMeta {
  user: string
  date: string
  message: string
}

export interface ProjectItem {
  owner: string
  repo: string
  branch: string
  branchKey: string
  push: Record<string, any>
  readme: string
  updatedAt: string
}

export interface BranchConfig {
  type?: string
  path?: string
  index?: string
  branch?: string
  tag?: boolean
  ignore?: string[]
}

export interface PageConfig {
  type: string
  path: string
  index: string
  branch: string
  tag: boolean
  ignore: string[]
  contentRoot: string
  hasIndex: boolean
}

export interface BranchOverview {
  owner: string
  repo: string
  branch: string
  branchKey: string
  config: BranchConfig
  push: Record<string, any>
  pageConfig: PageConfig
  readme: string
  repoUrl: string
  branchUrl?: string
  editUrlBase: string
  updatedAt: string
}

export type PreviewType = 'office' | 'pdf' | 'image' | 'svg' | 'markdown' | 'text' | 'code' | 'download'

export interface TreeNode {
  name: string
  path: string
  type: 'dir' | 'file'
  ext: string
  size: number
  isImage: boolean
  isSvg: boolean
  previewType: PreviewType
  meta: FileMeta
}

export interface CatalogNode {
  type: 'dir' | 'file'
  name: string
  children?: CatalogNode[]
  ext?: string
  file?: string
  meta: FileMeta
}

export interface FileContentResponse {
  path: string
  name: string
  ext: string
  size: number
  previewType: PreviewType
  meta: FileMeta
  encoding?: string
  content?: string
  rawUrl?: string
}

export interface MetaItem {
  path: string
  meta: FileMeta
}

export interface RecentItem {
  path: string
  name: string
  meta: FileMeta
}

export interface DeployTask {
  id: string
  bindingId: string
  owner?: string
  repo?: string
  branchKey?: string
  deliveryId: string
  event: string
  ref: string
  branch: string
  commitBefore: string
  commitAfter: string
  status: 'queued' | 'running' | 'success' | 'failed'
  error: string
  attempt: number
  progress?: number
  progressStage?: string
  progressDetail?: string
  createdAt: string
  startedAt: string
  finishedAt: string
}

export interface DeployStatus {
  state: 'idle' | 'queued' | 'running'
  task?: DeployTask
  lastTask?: DeployTask
}

export interface Credential {
  id: string
  platform: 'gitea' | 'gogs' | 'gitlab' | 'github'
  baseUrl: string
  authType: 'token' | 'basic'
  username: string
  name: string
  secretMasked: string
  secretLast4: string
  ownerUserId: string
  ownerUsername?: string
  enabled: boolean
  createdAt: string
  updatedAt: string
}

export type Visibility = 'public' | 'logged_in' | 'restricted' | 'admin_only'

export interface Binding {
  id: string
  credentialId: string
  credentialName?: string
  platform?: string
  owner: string
  ownerUserId: string
  ownerUsername?: string
  repo: string
  branch: string
  branchKey: string
  hookUrl: string
  webhookId: string
  enabled: boolean
  visibility: Visibility
  autoDeploy: boolean
  credentialEnabled?: boolean
  sizeBytes?: number
  contentSizeBytes?: number
  checkoutSizeBytes?: number
  createdAt: string
  updatedAt: string
  webhookSecret?: string
}

export interface UserOption {
  id: string
  username: string
  displayName: string
}

export interface BindingVisibility {
  bindingId: string
  visibility: Visibility
  users: UserOption[]
}

export interface AdminSessionItem {
  id: string
  userId: string
  username: string
  displayName: string
  ip: string
  userAgent: string
  createdAt: string
  expiresAt: string
  current: boolean
}

export interface ListResponse<T> {
  items: T[]
  total: number
  page: number
  pageSize: number
}

export interface AuditLog {
  id: string
  actorUserId: string
  actorUsername: string
  action: string
  target: string
  result: string
  ip: string
  detail?: string
  createdAt: string
}

export interface ProviderInfo {
  name: string
  enabled: boolean
  kind?: string
  loginUrl?: string
  ready?: boolean
  state?: string
  error?: string
}

export interface ProviderStatus {
  name: string
  kind: string
  configuredEnabled: boolean
  enabled: boolean
  ready: boolean
  state: string
  error?: string
}

export interface AuthProvidersResponse {
  providers: ProviderInfo[]
  providerStatuses?: ProviderStatus[]
  initialized: boolean
  setupRequired: boolean
  registrationEnabled: boolean
  setupTokenRequired?: boolean
  passwordPolicy?: PasswordPolicy
}

export interface SetupStatus {
  initialized: boolean
  setupRequired: boolean
  registrationEnabled: boolean
  setupTokenRequired?: boolean
  passwordPolicy?: PasswordPolicy
  siteName: string
}

export interface RegisterInput {
  username: string
  password: string
  displayName?: string
  email?: string
  setupToken?: string
}

export interface CredentialRepo {
  owner: string
  repo: string
  fullName: string
  defaultBranch: string
  description: string
  private: boolean
  webUrl: string
  unsupported?: boolean
  skipReason?: string
}

export interface CredentialBranch {
  name: string
  default: boolean
}

export interface CredentialReposResponse {
  items: CredentialRepo[]
  total: number
  truncated: boolean
  skipped?: CredentialRepo[]
  warnings?: string[]
}

export interface CredentialBranchesResponse {
  items: CredentialBranch[]
  total: number
  truncated: boolean
}

export interface SearchItem {
  path: string
  name: string
  dir: string
  ext: string
  previewType: PreviewType
}

export interface SearchResult {
  items: SearchItem[]
  total: number
  truncated: boolean
}

export interface DiskDirMetrics {
  key?: string
  name: string
  path: string
  sizeBytes: number
  exists?: boolean
  cacheable?: boolean
}

export interface DiskFilesystemMetrics {
  path: string
  totalBytes: number
  usedBytes: number
  freeBytes: number
  usedPercent: number
  usageUnsupported?: boolean
}

export interface DiskMetrics {
  directories: DiskDirMetrics[]
  breakdown?: DiskDirMetrics[]
  totalBytes?: number
  filesystem: DiskFilesystemMetrics
}

export interface ProcessMetrics {
  cpuPercent: number
  rssBytes: number
  heapAllocBytes: number
  heapSysBytes: number
  sysBytes: number
  numGC: number
  goroutines: number
  cpuUnsupported?: boolean
  rssUnsupported?: boolean
}

export interface HealthResponse {
  status: string
  database: {
    ok: boolean
    path: string
  }
  paths?: Record<string, { path: string; writable: boolean }>
  deploy?: {
    running: number
    queued: number
    maxConcurrent: number
  }
  fileInfo?: {
    mode: string
    indexedBranches: number
  }
  log?: {
    level: string
    file: boolean
    source: boolean
    accessEnabled: boolean
    accessSeparateFile: boolean
    skipHealth: boolean
    skipStatic: boolean
    rotation?: {
      maxSizeMb: number
      maxBackups: number
      maxAgeDays: number
      compress: boolean
    }
    mainFile?: string
    accessFile?: string
    writeFailures?: number
  }
  process?: ProcessMetrics
  disk?: DiskMetrics
  version?: string
  uptimeSeconds?: number
}

export interface LogTailResponse {
  file: string
  path: string
  exists: boolean
  lines: string[]
  lineCount: number
  maxLines: number
  truncated: boolean
}
