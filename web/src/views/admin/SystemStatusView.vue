<template>
  <div>
    <div class="admin-view-head actions-only">
      <div class="actions-row">
        <span v-if="healthUpdatedAt" class="faint">最近刷新 {{ healthUpdatedAt }}</span>
        <el-button :loading="healthLoading" @click="refreshAll">刷新健康状态</el-button>
      </div>
    </div>

    <div v-if="healthError" class="error-alert" role="alert">
      <span>健康状态加载失败：{{ healthError }}</span>
      <el-button size="small" @click="loadHealth">重试</el-button>
    </div>

    <div v-if="configError" class="error-alert" role="alert">
      <span>系统信息加载失败：{{ configError }}</span>
      <el-button size="small" @click="loadConfig">重试</el-button>
    </div>

    <div v-if="!health && healthLoading" class="loading-block">正在加载系统状态…</div>

    <template v-if="health">
      <div class="admin-section">
        <div class="section-head-row">
          <h2>健康状态</h2>
          <div class="actions-row">
            <el-button v-if="auth.canWriteAdmin" size="small" type="primary" :loading="rebuilding" @click="rebuild">重建缓存与索引</el-button>
          </div>
        </div>
        <p class="faint health-note">进程资源随健康状态实时采样；磁盘目录大小、分维度占用与文件系统用量由服务端缓存约 60 秒。「重建缓存与元信息索引」会清空派生缓存并重新扫描已发布项目。</p>
        <table class="kv-table">
          <tr>
            <th>总体状态</th>
            <td><span class="status-pill" :class="healthStatusClass"><span class="dot"></span>{{ healthStatusLabel }}</span></td>
          </tr>
          <tr><th>版本</th><td class="mono-text">{{ health.version || '—' }}</td></tr>
          <tr><th>数据库</th><td>{{ health.database?.ok ? '正常' : '异常' }} <span class="faint mono-text">{{ health.database?.path }}</span></td></tr>
          <tr><th>部署队列</th><td>运行中 {{ health.deploy?.running }} · 排队 {{ health.deploy?.queued }} · 并发上限 {{ health.deploy?.maxConcurrent }}</td></tr>
          <tr><th>文件元信息</th><td>模式 {{ fileInfoModeLabel(health.fileInfo?.mode) }} · 已就绪索引分支 {{ health.fileInfo?.indexedBranches }}</td></tr>
          <tr><th>运行时长</th><td>{{ health.uptimeSeconds ?? '—' }} 秒<span v-if="uptimeText" class="faint">（{{ uptimeText }}）</span></td></tr>
        </table>

        <div class="health-sub">
          <h3>进程资源</h3>
          <div class="metric-grid">
            <div class="metric">
              <span class="metric-label">CPU 使用率</span>
              <span class="metric-value">{{ health.process?.cpuUnsupported ? '—' : formatPercent(health.process?.cpuPercent) }}</span>
            </div>
            <div class="metric">
              <span class="metric-label">进程内存（RSS）</span>
              <span class="metric-value">{{ health.process?.rssUnsupported ? '—' : formatBytes(health.process?.rssBytes) }}</span>
            </div>
            <div class="metric">
              <span class="metric-label">Go Heap（Alloc / Sys）</span>
              <span class="metric-value">{{ formatBytes(health.process?.heapAllocBytes) }} / {{ formatBytes(health.process?.heapSysBytes) }}</span>
            </div>
            <div class="metric">
              <span class="metric-label">Go Sys</span>
              <span class="metric-value">{{ formatBytes(health.process?.sysBytes) }}</span>
            </div>
            <div class="metric">
              <span class="metric-label">Goroutines</span>
              <span class="metric-value">{{ formatNumber(health.process?.goroutines) }}</span>
            </div>
            <div class="metric">
              <span class="metric-label">GC 次数</span>
              <span class="metric-value">{{ formatNumber(health.process?.numGC) }}</span>
            </div>
          </div>
        </div>
      </div>

      <div v-if="config" class="config-grid">
        <div class="admin-section">
          <h2>站点与服务</h2>
          <table class="kv-table">
            <tr><th>监听地址</th><td class="mono-text">{{ config.server?.host }}:{{ config.server?.port }}</td></tr>
            <tr><th>对外地址</th><td class="mono-text">{{ config.server?.publicUrl || '未配置（Webhook 注册与外部登录回调需要配置）' }}</td></tr>
          </table>
        </div>

        <div class="admin-section">
          <h2>路径（只读）</h2>
          <table class="kv-table">
            <tr>
              <th>projects</th>
              <td class="mono-text">{{ config.paths?.projectRoot }} <span class="badge" :class="config.paths?.writable?.projectRoot ? 'badge-success' : 'badge-danger'">{{ config.paths?.writable?.projectRoot ? '可写' : '不可写' }}</span></td>
            </tr>
            <tr>
              <th>repos（工作区）</th>
              <td class="mono-text">{{ config.paths?.checkoutRoot }} <span class="badge" :class="config.paths?.writable?.checkoutRoot ? 'badge-success' : 'badge-danger'">{{ config.paths?.writable?.checkoutRoot ? '可写' : '不可写' }}</span></td>
            </tr>
            <tr><th>logs</th><td class="mono-text">{{ config.paths?.logDir }}</td></tr>
            <tr><th>data</th><td class="mono-text">{{ config.paths?.dataDir }}</td></tr>
            <tr><th>SQLite 数据库</th><td class="mono-text">{{ config.paths?.database }}</td></tr>
          </table>
        </div>

        <div class="admin-section">
          <h2>安全与认证</h2>
          <table class="kv-table">
            <tr>
              <th>主密钥</th>
              <td>
                <span class="badge" :class="config.security?.masterKeyConfigured ? 'badge-success' : 'badge-warning'">{{ config.security?.masterKeyConfigured ? '已配置' : '未配置' }}</span>
                <span v-if="config.security?.masterKeyId" class="faint mono-text key-id-text">key_id={{ config.security.masterKeyId }}</span>
              </td>
            </tr>
            <tr><th>Cookie Secure</th><td>{{ config.security?.cookieSecure ? '开启' : '关闭' }}</td></tr>
            <tr><th>会话有效期</th><td>{{ config.security?.sessionTtlHours }} 小时</td></tr>
            <tr><th>登录限流</th><td>每 5 分钟 {{ config.security?.loginRateLimit }} 次失败</td></tr>
            <tr><th>本地登录</th><td>{{ config.auth?.local?.enabled ? '启用' : '禁用' }}</td></tr>
            <tr>
              <th>本地注册</th>
              <td>
                <span class="badge" :class="config.auth?.local?.registrationEnabled ? 'badge-success' : 'badge-muted'">
                  {{ config.auth?.local?.registrationEnabled ? '启用' : '禁用' }}
                </span>
              </td>
            </tr>
            <tr><th>OIDC</th><td>{{ config.auth?.oidc?.enabled ? `启用 · ${config.auth.oidc.issuerUrl}` : '未启用' }}</td></tr>
            <tr><th>OAuth2</th><td>{{ config.auth?.oauth2?.enabled ? '启用' : '未启用' }}</td></tr>
            <tr><th>LDAP</th><td>{{ config.auth?.ldap?.enabled ? `启用 · ${config.auth.ldap.url}` : '未启用' }}</td></tr>
          </table>
        </div>

        <div class="admin-section">
          <h2>部署与文件元信息</h2>
          <table class="kv-table">
            <tr><th>部署并发上限</th><td>{{ config.deploy?.maxConcurrent }}（1-16）</td></tr>
            <tr><th>新绑定默认自动部署</th><td>{{ config.deploy?.autoEnabledDefault !== false ? '启用' : '关闭' }}</td></tr>
            <tr><th>任务保留策略</th><td>保留 {{ config.deploy?.retentionDays ?? 90 }} 天 · 最多 {{ config.deploy?.maxTasks ?? 1000 }} 条</td></tr>
            <tr><th>Webhook 自动维护</th><td>{{ config.hook?.autoSync !== false ? '启用' : '关闭' }}</td></tr>
            <tr><th>部署失败通知</th><td class="mono-text">{{ config.notify?.deployFailureWebhookUrl || '未配置' }}</td></tr>
            <tr><th>非管理员平台功能</th><td>{{ config.platform?.userFeaturesEnabled !== false ? '允许' : '已关闭' }}</td></tr>
            <tr><th>审计日志保留</th><td>{{ config.audit?.retentionDays === 0 ? '永久保留' : `${config.audit?.retentionDays ?? 180} 天` }}</td></tr>
            <tr><th>时间与访问</th><td>时区 {{ config.site?.timezone || '服务器本地' }} · 下载{{ config.content?.allowDownload ? '允许' : '禁止' }} · 匿名访问{{ config.content?.allowAnonymous !== false ? '允许' : '关闭' }} · 默认可见性 {{ visibilityLabel(config.content?.defaultVisibility) }}</td></tr>
            <tr><th>文件元信息模式</th><td>{{ fileInfoModeLabel(config.fileInfo?.mode) }}</td></tr>
            <tr><th>首次索引范围</th><td>最近 {{ config.fileInfo?.initialScanDays }} 天 / 最多 {{ config.fileInfo?.initialScanMaxCommits }} 个提交</td></tr>
            <tr><th>日志级别 / 文件</th><td>{{ config.log?.effectiveLevel || config.log?.level }} / {{ config.log?.file ? '写入文件' : '仅 stdout' }}（source {{ config.log?.source ? '开启' : '关闭' }}）</td></tr>
            <tr>
              <th>访问日志</th>
              <td>
                {{ config.log?.access?.enabled ? '启用' : '关闭' }}
                <span v-if="config.log?.access?.enabled"> · {{ config.log?.access?.separateFile ? '独立文件 access.log' : '合并到主日志' }}</span>
                <span v-if="config.log?.access?.enabled" class="faint">
                  · healthz {{ config.log?.access?.skipHealth ? '降级 debug' : '正常记录' }}
                  · 静态资源 {{ config.log?.access?.skipStatic ? '降级 debug' : '正常记录' }}
                </span>
              </td>
            </tr>
            <tr>
              <th>日志轮转</th>
              <td>
                单文件 {{ config.log?.rotation?.maxSizeMb ?? 50 }} MB · 保留 {{ config.log?.rotation?.maxBackups ?? 5 }} 个 ·
                {{ config.log?.rotation?.maxAgeDays ?? 30 }} 天 · 压缩{{ config.log?.rotation?.compress !== false ? '开启' : '关闭' }}
                <span v-if="health?.log?.writeFailures" class="faint"> · 写入失败 {{ health.log.writeFailures }} 次</span>
              </td>
            </tr>
          </table>
        </div>
      </div>

      <div v-if="auth.isAdmin" class="admin-section">
        <div class="section-head-row">
          <h2>最近日志</h2>
          <div class="actions-row">
            <el-select v-model="logFile" size="small" style="width: 150px" @change="loadLogTail">
              <el-option label="主日志 gitage.log" value="main" />
              <el-option label="访问日志 access.log" value="access" />
            </el-select>
            <el-input-number v-model="logLineLimit" size="small" :min="20" :max="1000" :step="50" />
            <el-button size="small" :loading="logLoading" @click="loadLogTail">刷新日志</el-button>
          </div>
        </div>
        <p class="faint health-note">
          只读展示服务端最近日志尾部（最多 1000 行，单次读取末尾 2 MiB），路径：<span class="mono-text">{{ logMeta?.path || (logFile === 'access' ? health?.log?.accessFile : health?.log?.mainFile) || '—' }}</span>
          <span v-if="logMeta && !logMeta.exists" class="faint">（文件尚不存在或未启用文件日志）</span>
          <span v-if="logMeta?.truncated" class="faint">（已截断）</span>
        </p>
        <div v-if="logError" class="error-alert" role="alert">
          <span>日志加载失败：{{ logError }}</span>
          <el-button size="small" @click="loadLogTail">重试</el-button>
        </div>
        <div v-if="logLoading && logLines.length === 0" class="loading-block">正在加载日志…</div>
        <pre v-else-if="logLines.length > 0" class="log-tail">{{ logLines.join('\n') }}</pre>
        <div v-else-if="!logError" class="hint">暂无日志行。</div>
      </div>

      <div class="admin-section">
        <div class="section-head-row">
          <h2>在线会话</h2>
          <div class="actions-row">
            <span class="faint">共 {{ sessions.length }} 个有效会话</span>
            <el-button size="small" :loading="sessionsLoading" @click="loadSessions">刷新会话</el-button>
          </div>
        </div>
        <div v-if="sessionsError" class="error-alert" role="alert">
          <span>{{ sessionsError }}</span>
          <el-button size="small" @click="loadSessions">重试</el-button>
        </div>
        <div v-if="sessionsLoading && sessions.length === 0" class="loading-block">正在加载在线会话…</div>
        <div v-else-if="!sessionsError && sessions.length === 0" class="hint">当前没有有效会话。</div>
        <div v-else class="table-wrap">
          <el-table :data="sessions" style="width: 100%">
            <el-table-column label="用户" min-width="130">
              <template #default="{ row }">
                <span class="mono-text">{{ row.username || row.userId }}</span>
                <span v-if="row.current" class="badge badge-primary current-session-badge">当前会话</span>
              </template>
            </el-table-column>
            <el-table-column label="创建时间" width="160">
              <template #default="{ row }">{{ absoluteTime(row.createdAt) }}</template>
            </el-table-column>
            <el-table-column label="过期时间" width="160">
              <template #default="{ row }">{{ absoluteTime(row.expiresAt) }}</template>
            </el-table-column>
            <el-table-column prop="ip" label="IP" width="120" show-overflow-tooltip />
            <el-table-column prop="userAgent" label="User-Agent" min-width="180" show-overflow-tooltip />
            <el-table-column v-if="auth.canWriteAdmin" label="操作" width="110">
              <template #default="{ row }">
                <el-button size="small" type="danger" link @click="revokeSession(row)">强制下线</el-button>
              </template>
            </el-table-column>
          </el-table>
        </div>
      </div>

      <div class="admin-section">
        <h2>本地数据占用</h2>
        <p class="faint usage-note">展示本程序当前占用的各项本地数据，各维度互不重复计算；合计为下列维度之和。仓库检出缓存与发布暂存可重建，清理不会影响已发布项目内容。</p>

        <div class="total-card">
          <div class="total-label">本程序运行数据合计</div>
          <div class="total-value">{{ formatBytes(diskTotalBytes) }}</div>
          <div class="faint total-hint">共 {{ diskBreakdown.length }} 个维度；文件系统整体容量见右侧卡片</div>
        </div>

        <div class="disk-grid">
          <table class="kv-table breakdown-table">
            <thead>
              <tr>
                <th>维度</th>
                <th>占用</th>
                <th>路径</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(dir, idx) in diskBreakdown" :key="dir.key || dir.name || idx" :class="{ 'dim-missing': dir.exists === false }">
                <th>
                  <span class="dim-name">{{ dir.name || '目录' }}</span>
                  <span v-if="isCacheable(dir)" class="badge badge-warning dim-badge">缓存 · 可重建</span>
                  <span v-else class="badge dim-badge" :class="dimensionBadgeClass(dir)">{{ dimensionKindLabel(dir) }}</span>
                </th>
                <td class="dim-size">{{ formatBytes(dir.sizeBytes ?? 0) }}</td>
                <td class="mono-text dim-path">
                  {{ dir.path || '—' }}
                  <span v-if="dir.exists === false || !dir.path" class="faint">（未配置或路径不存在）</span>
                </td>
              </tr>
              <tr v-if="diskBreakdown.length === 0">
                <th>占用维度</th>
                <td colspan="2">—</td>
              </tr>
            </tbody>
          </table>

          <div class="fs-card">
            <div class="fs-head">
              <span>文件系统</span>
              <span class="faint mono-text">{{ diskFilesystem?.path || '—' }}</span>
            </div>
            <div class="fs-usage">
              <span>总 {{ diskUsageAvailable ? formatBytes(diskFilesystem?.totalBytes) : '—' }}</span>
              <span>已用 {{ diskUsageAvailable ? formatBytes(diskFilesystem?.usedBytes) : '—' }}</span>
              <span>可用 {{ diskUsageAvailable ? formatBytes(diskFilesystem?.freeBytes) : '—' }}</span>
              <span>使用率 {{ diskUsageAvailable ? formatPercent(diskFilesystem?.usedPercent) : '—' }}</span>
            </div>
            <el-progress
              v-if="hasDiskUsage"
              :percentage="diskUsedPercent"
              :stroke-width="10"
              :show-text="false"
              :status="diskUsedPercent >= 90 ? 'exception' : ''"
            />
            <div v-else class="faint">—</div>
          </div>
        </div>

        <div class="usage-classification faint">
          <span><strong>缓存 / 可重建：</strong>仓库检出缓存、发布暂存</span>
          <span><strong>持久数据：</strong>项目内容、其他数据、日志、数据库</span>
        </div>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { adminGetConfig, adminHealth, adminListSessions, adminRebuildCache, adminRevokeSession, adminTailLogs } from '@/api'
import { errorMessage } from '@/api/client'
import type { AdminSessionItem, DiskDirMetrics, DiskFilesystemMetrics, HealthResponse, LogTailResponse } from '@/types'
import { absoluteTime } from '@/utils/time'
import { useAuthStore } from '@/stores/auth'

const auth = useAuthStore()
const sessions = ref<AdminSessionItem[]>([])
const sessionsLoading = ref(false)
const sessionsError = ref('')

const health = ref<HealthResponse | null>(null)
const healthLoading = ref(false)
const healthError = ref('')
const config = ref<Record<string, any> | null>(null)
const configError = ref('')
const rebuilding = ref(false)
const healthUpdatedAt = ref('')

const logFile = ref<'main' | 'access'>('main')
const logLineLimit = ref(200)
const logLines = ref<string[]>([])
const logMeta = ref<LogTailResponse | null>(null)
const logLoading = ref(false)
const logError = ref('')

const diskBreakdown = computed<DiskDirMetrics[]>(() => {
  const disk = health.value?.disk
  if (!disk) return []
  if (Array.isArray(disk.breakdown)) return disk.breakdown
  return Array.isArray(disk.directories) ? disk.directories : []
})

const diskTotalBytes = computed<number | null>(() => {
  const disk = health.value?.disk
  if (!disk) return null
  const total = toNumber(disk.totalBytes)
  if (total !== null) return total
  let sum = 0
  for (const d of diskBreakdown.value) sum += toNumber(d.sizeBytes) ?? 0
  return sum
})

const diskFilesystem = computed<DiskFilesystemMetrics | null>(() => {
  const fs = health.value?.disk?.filesystem
  return fs && typeof fs === 'object' ? fs : null
})

const diskUsageAvailable = computed(() => {
  const fs = diskFilesystem.value
  if (!fs || fs.usageUnsupported) return false
  const total = toNumber(fs.totalBytes)
  return total !== null && total > 0
})

const hasDiskUsage = computed(() => diskUsageAvailable.value)

const diskUsedPercent = computed(() => {
  const fs = diskFilesystem.value
  if (!fs) return 0
  let p = toNumber(fs.usedPercent)
  if (p === null) {
    const total = toNumber(fs.totalBytes)
    const used = toNumber(fs.usedBytes)
    p = total && total > 0 && used !== null ? (used / total) * 100 : 0
  }
  return Math.max(0, Math.min(100, Number(p.toFixed(1))))
})

const uptimeText = computed(() => {
  const seconds = toNumber(health.value?.uptimeSeconds)
  if (seconds === null || seconds < 60) return ''
  const days = Math.floor(seconds / 86400)
  const hours = Math.floor((seconds % 86400) / 3600)
  const minutes = Math.floor((seconds % 3600) / 60)
  const parts: string[] = []
  if (days > 0) parts.push(`${days} 天`)
  if (hours > 0) parts.push(`${hours} 小时`)
  if (minutes > 0 || parts.length === 0) parts.push(`${minutes} 分钟`)
  return parts.join(' ')
})

function isCacheable(dir: DiskDirMetrics): boolean {
  return dir.cacheable === true || dir.key === 'checkout_cache' || dir.key === 'staging'
}

function dimensionKindLabel(dir: DiskDirMetrics): string {
  switch (dir.key) {
    case 'project_content':
      return '项目'
    case 'logs':
      return '日志'
    case 'database':
    case 'data':
      return '持久数据'
    default:
      return '数据'
  }
}

function dimensionBadgeClass(dir: DiskDirMetrics): string {
  if (dir.key === 'project_content') return 'badge-info'
  if (dir.key === 'logs') return 'badge-muted'
  return 'badge-muted'
}

const healthStatusLabel = computed(() => {
  const s = health.value?.status || ''
  if (s === 'ok') return '正常'
  if (s === 'degraded') return '降级'
  if (s === 'error' || s === 'fail' || s === 'failed') return '异常'
  return s || '—'
})

const healthStatusClass = computed(() => {
  const s = health.value?.status || ''
  if (s === 'ok') return 'status-success'
  if (s === 'degraded') return 'status-degraded'
  return 'status-failed'
})

function fileInfoModeLabel(mode: unknown): string {
  if (mode === 'off') return '关闭'
  if (mode === 'lazy') return '按需读取'
  if (mode === 'indexed') return '预索引'
  return mode ? String(mode) : '—'
}

function visibilityLabel(v: unknown): string {
  switch (v) {
    case 'public':
      return '公开'
    case 'logged_in':
      return '任意登录用户'
    case 'restricted':
      return '指定用户'
    case 'admin_only':
      return '仅管理员'
    default:
      return v ? String(v) : '公开'
  }
}

function toNumber(v: unknown): number | null {
  return typeof v === 'number' && Number.isFinite(v) ? v : null
}

function formatNumber(v: unknown): string {
  const n = toNumber(v)
  if (n === null) return '—'
  return Math.round(n).toLocaleString('zh-CN')
}

function formatPercent(v: unknown): string {
  const n = toNumber(v)
  if (n === null) return '—'
  return `${n.toFixed(1)}%`
}

function formatBytes(v: unknown): string {
  const n = toNumber(v)
  if (n === null || n < 0) return '—'
  if (n < 1024) return `${Math.round(n)} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
  if (n < 1024 * 1024 * 1024) return `${(n / 1024 / 1024).toFixed(1)} MB`
  return `${(n / 1024 / 1024 / 1024).toFixed(2)} GB`
}

function clockText(): string {
  const d = new Date()
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
}

async function loadHealth() {
  healthLoading.value = true
  healthError.value = ''
  try {
    health.value = await adminHealth()
    healthUpdatedAt.value = clockText()
  } catch (e) {
    healthError.value = errorMessage(e)
  } finally {
    healthLoading.value = false
  }
}

async function loadConfig() {
  configError.value = ''
  try {
    config.value = await adminGetConfig()
  } catch (e) {
    configError.value = errorMessage(e)
  }
}

async function loadSessions() {
  sessionsLoading.value = true
  sessionsError.value = ''
  try {
    const res = await adminListSessions()
    sessions.value = res.items
  } catch (e) {
    sessionsError.value = errorMessage(e)
  } finally {
    sessionsLoading.value = false
  }
}

async function revokeSession(row: AdminSessionItem) {
  try {
    await ElMessageBox.confirm(`确认强制下线用户 ${row.username || row.userId} 的该会话？`, '强制下线', { type: 'warning' })
  } catch {
    return
  }
  try {
    await adminRevokeSession(row.id)
    ElMessage.success('会话已强制下线')
    if (row.current) {
      await auth.logout()
      window.location.href = '/manage/login'
      return
    }
    await loadSessions()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  }
}

async function loadLogTail() {
  if (!auth.isAdmin) return
  logLoading.value = true
  logError.value = ''
  try {
    const res = await adminTailLogs({ file: logFile.value, lines: logLineLimit.value })
    logMeta.value = res
    logLines.value = res.lines || []
  } catch (e) {
    logError.value = errorMessage(e)
  } finally {
    logLoading.value = false
  }
}

async function refreshAll() {
  await Promise.all([loadHealth(), loadConfig(), loadSessions(), loadLogTail()])
}

async function rebuild() {
  try {
    await ElMessageBox.confirm(
      '重建缓存与元信息索引会清空派生缓存并重新扫描全部已发布项目的目录与文件元信息，期间系统状态可能短暂变化。已发布内容本身不会被修改。确认继续？',
      '重建缓存与索引',
      { type: 'warning', confirmButtonText: '确认重建', cancelButtonText: '取消' },
    )
  } catch {
    return
  }
  rebuilding.value = true
  try {
    const res = await adminRebuildCache()
    ElMessage.success(`缓存已重建：${res.projects} 个项目 / ${res.branches} 个分支，耗时 ${res.elapsedMs} ms`)
    await loadHealth()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    rebuilding.value = false
  }
}

onMounted(refreshAll)
</script>

<style scoped>
.config-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(380px, 1fr));
  gap: 16px;
  margin-bottom: 16px;
}
.config-grid .admin-section {
  margin-bottom: 0;
}
.section-head-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  margin-bottom: 12px;
}
.section-head-row h2 {
  margin: 0;
}
.health-note,
.usage-note {
  margin: 0 0 10px;
  line-height: 1.5;
}
.health-sub {
  margin-top: 16px;
}
.health-sub h3 {
  font-size: 13px;
  font-weight: 600;
  margin: 0 0 8px;
  color: var(--text);
}
.metric-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
  gap: 10px;
}
.metric {
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  background: var(--surface-muted);
  padding: 8px 10px;
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}
.metric-label {
  font-size: 12px;
  color: var(--text-muted);
}
.metric-value {
  font-size: 13px;
  font-weight: 600;
  font-family: var(--font-mono);
  overflow-wrap: anywhere;
}
.total-card {
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  background: var(--surface-muted);
  padding: 12px 14px;
  margin-bottom: 14px;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.total-label {
  font-size: 12px;
  color: var(--text-muted);
}
.total-value {
  font-size: 22px;
  font-weight: 700;
  font-family: var(--font-mono);
  line-height: 1.3;
}
.total-hint {
  font-size: 12px;
}
.disk-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(320px, 1fr));
  gap: 16px;
  align-items: start;
}
.breakdown-table {
  table-layout: fixed;
}
.breakdown-table th,
.breakdown-table td {
  vertical-align: middle;
}
.breakdown-table th:first-child {
  width: 250px;
}
.breakdown-table th:nth-child(2),
.breakdown-table td:nth-child(2) {
  width: 100px;
}
.breakdown-table thead th {
  font-size: 12px;
  color: var(--text-muted);
  border-bottom: 1px solid var(--border);
  padding-bottom: 8px;
}
.dim-name {
  margin-right: 6px;
}
.dim-badge {
  margin-left: 2px;
  vertical-align: middle;
}
.dim-size {
  font-family: var(--font-mono);
  font-weight: 600;
  white-space: nowrap;
}
.dim-path {
  overflow-wrap: anywhere;
}
.dim-missing {
  color: var(--text-faint);
}
.dim-missing .dim-size {
  font-weight: 500;
  color: var(--text-muted);
}
.usage-classification {
  margin-top: 12px;
  display: flex;
  flex-wrap: wrap;
  gap: 4px 18px;
  font-size: 12px;
}
.key-id-text {
  margin-left: 6px;
}
.log-tail {
  margin: 0;
  padding: 10px 12px;
  max-height: 480px;
  overflow: auto;
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  background: var(--surface-muted);
  font-family: var(--font-mono);
  font-size: 12px;
  line-height: 1.5;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.current-session-badge {
  margin-left: 6px;
}
.fs-card {
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  background: var(--surface-muted);
  padding: 10px 12px;
  min-width: 0;
}
.fs-head {
  display: flex;
  justify-content: space-between;
  align-items: baseline;
  gap: 8px;
  flex-wrap: wrap;
  font-size: 13px;
  font-weight: 600;
  margin-bottom: 6px;
  overflow-wrap: anywhere;
}
.fs-usage {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 12px;
  font-size: 12px;
  color: var(--text-muted);
  margin-bottom: 8px;
}
@media (max-width: 767px) {
  .config-grid {
    grid-template-columns: minmax(0, 1fr);
  }
  .disk-grid {
    grid-template-columns: minmax(0, 1fr);
  }
  .breakdown-table {
    table-layout: auto;
  }
  .breakdown-table th:first-child {
    width: auto;
  }
  .section-head-row {
    align-items: flex-start;
  }
}
</style>
