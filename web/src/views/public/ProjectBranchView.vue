<template>
  <div class="branch-page">
    <DeployBanner :status="deployStatus" />

    <div v-if="error || forbidden || unauthorized" class="page-container">
      <div v-if="notFound" class="not-found-block">
        <EmptyState title="项目或分支不存在" description="该仓库分支尚未部署，或地址中的 owner/repo/分支名有误。">
          <router-link to="/projects/">返回项目列表</router-link>
        </EmptyState>
      </div>
      <div v-else-if="forbidden" class="not-found-block">
        <EmptyState title="无权访问该仓库" description="该仓库分支可能为私有、仅限登录用户或仅限授权用户访问。如需访问请联系仓库所有者或管理员授权。">
          <a href="/manage/login">切换到有权限的账号登录</a>
        </EmptyState>
      </div>
      <div v-else-if="unauthorized" class="not-found-block">
        <EmptyState title="请先登录后访问内容" description="站点当前要求登录后才能查看已发布的内容。">
          <a href="/manage/login">前往登录</a>
        </EmptyState>
      </div>
      <div v-else class="error-alert">
        <span>加载失败：{{ error }}</span>
        <el-button size="small" @click="load">重试</el-button>
      </div>
    </div>

    <div v-else-if="loading && !overview && !error && !forbidden && !unauthorized" class="loading-block">正在加载项目…</div>

    <template v-if="overview">
      <!-- Branch header -->
      <div class="branch-bar">
        <div class="branch-bar-inner">
          <div class="branch-ident">
            <router-link class="repo-name" :to="`/projects/${encodeURIComponent(owner)}`" :title="owner">{{ owner }}</router-link>
            <span class="sep">/</span>
            <span class="repo-name strong" :title="repo">{{ repo }}</span>
            <span class="branch-tag mono-text" :title="overview.branch">{{ overview.branch }}</span>
            <a v-if="overview.branchUrl || overview.repoUrl" class="external-link" :href="overview.branchUrl || overview.repoUrl" target="_blank" rel="noopener noreferrer">源码仓库 ↗</a>
          </div>
          <div class="branch-meta">
            <template v-if="latestCommit">
              <span class="commit-msg" :title="latestCommit.message">{{ latestCommit.message }}</span>
              <span class="faint commit-author" :title="latestCommit.author">· {{ latestCommit.author }} ·</span>
            </template>
            <RelativeTime :date="overview.updatedAt" />
            <router-link v-if="mode === 'explorer'" class="el-button el-button--small" :to="publicProjectPath(owner, repo, branchKey)">文档首页</router-link>
            <router-link v-else class="el-button el-button--small" :to="publicProjectPath(owner, repo, branchKey) + '?view=dir'">目录浏览</router-link>
            <el-button size="small" @click="openRecent">最近更新</el-button>
            <el-button v-if="manageableBinding" size="small" @click="visibilityOpen = true">仓库设置</el-button>
          </div>
        </div>
      </div>

      <div v-if="loading" class="loading-block">正在加载内容…</div>

      <!-- Document/explorer all file previews keep the catalog sidebar -->
      <div v-else-if="mode === 'file'" class="doc-layout" :class="{ 'no-toc': toc.length === 0 }">
        <aside class="catalog-pane" :class="{ open: catalogOpen }" aria-label="文档目录">
          <div class="pane-head">
            <span>文档目录</span>
            <button type="button" class="pane-close" @click="catalogOpen = false">关闭</button>
          </div>
          <FileSearch class="pane-search" :owner="owner" :repo="repo" :branch-key="branchKey" @select="onCatalogSelect" />
          <div v-if="catalogLoading" class="faint pane-empty">目录加载中…</div>
          <div v-else-if="catalog.length === 0" class="faint pane-empty">目录为空</div>
          <nav v-else class="catalog-scroll" aria-label="文档目录树">
            <CatalogTree :items="catalog" :current-path="currentPath" @select="onCatalogSelect" />
          </nav>
        </aside>
        <div class="mobile-pane-bar">
          <el-button size="small" @click="catalogOpen = true">文档目录</el-button>
          <span class="mono-text faint">{{ currentPath }}</span>
        </div>

        <main class="doc-main" :class="{ expanded }">
          <div class="doc-file-head">
            <div class="doc-file-title">
              <h1 class="page-title" :title="file?.name || currentPath">{{ file?.name || currentPath }}</h1>
              <div class="doc-file-sub faint">
                <span class="mono-text current-path-text" :title="currentPath">{{ currentPath }}</span>
                <template v-if="file?.meta?.date">
                  <span>·</span>
                  <RelativeTime :date="file.meta.date" />
                  <UpdateBadge :date="file.meta.date" />
                  <span class="commit-inline" :title="file.meta.message">{{ file.meta.message }}</span>
                </template>
              </div>
            </div>
            <div class="doc-file-actions">
              <router-link v-if="!docLayout" class="el-button el-button--small" :to="parentDirLink">返回目录</router-link>
              <a v-if="currentEditUrl" class="el-button el-button--small" :href="currentEditUrl" target="_blank" rel="noopener noreferrer">在 Git 平台编辑</a>
              <a v-if="allowDownload" class="el-button el-button--small" :href="currentDownloadUrl">下载</a>
              <el-button
                size="small"
                :aria-pressed="expanded"
                :aria-label="expanded ? '退出放大' : '放大'"
                @click="toggleExpanded"
              >
                {{ expanded ? '退出放大' : '放大' }}
              </el-button>
            </div>
          </div>
          <div v-if="fileError" class="error-alert">
            <span>文件加载失败：{{ fileError }}</span>
            <el-button size="small" @click="load">重试</el-button>
          </div>
          <FilePreview
            v-else-if="file"
            :file="file"
            :meta="metaInfo || defaultMeta"
            :owner="owner"
            :repo="repo"
            :branch-key="branchKey"
            :content-root="overview.pageConfig.contentRoot"
            :allow-download="allowDownload"
            @toc="onToc"
          />
          <nav v-if="toc.length > 0" class="toc-mobile" aria-label="本页目录">
            <span class="faint">本页目录：</span>
            <a v-for="item in toc" :key="item.id" :href="`#${item.id}`" @click.prevent="scrollToHeading(item.id)">{{ item.text }}</a>
          </nav>
        </main>

        <aside v-if="toc.length > 0" class="toc-pane" aria-label="本页目录">
          <div class="toc-title">本页目录</div>
          <ul class="toc-list">
            <li v-for="item in toc" :key="item.id" :class="`toc-level-${item.level}`">
              <a :href="`#${item.id}`" @click.prevent="scrollToHeading(item.id)">{{ item.text }}</a>
            </li>
          </ul>
        </aside>
      </div>

      <!-- Directory browse -->
      <div v-else-if="mode === 'explorer'" class="page-container explorer-page" :class="{ 'is-expanded': expanded }">
        <div class="explorer-head">
          <div>
            <h1 class="page-title">{{ repo }} <span class="branch-inline mono-text">{{ overview.branch }}</span></h1>
            <div class="breadcrumbs" aria-label="目录路径">
              <router-link :to="publicProjectPath(owner, repo, branchKey)">根目录</router-link>
              <template v-for="(seg, idx) in crumbSegments" :key="seg.path">
                <span class="sep">/</span>
                <router-link v-if="idx < crumbSegments.length - 1" :to="publicProjectPath(owner, repo, branchKey) + encodePath(seg.path) + '/'" :title="seg.name">{{ seg.name }}</router-link>
                <span v-else class="current-crumb" :title="seg.name">{{ seg.name }}</span>
              </template>
            </div>
          </div>
          <div class="explorer-head-actions">
            <FileSearch class="explorer-search" :owner="owner" :repo="repo" :branch-key="branchKey" @select="onCatalogSelect" />
            <a v-if="overview.branchUrl || overview.repoUrl" class="el-button el-button--small" :href="overview.branchUrl || overview.repoUrl" target="_blank" rel="noopener noreferrer">源码仓库</a>
            <el-button
              size="small"
              :aria-pressed="expanded"
              :aria-label="expanded ? '退出放大' : '放大'"
              @click="toggleExpanded"
            >
              {{ expanded ? '退出放大' : '放大' }}
            </el-button>
          </div>
        </div>
        <div v-if="treeError" class="error-alert">
          <span>目录加载失败：{{ treeError }}</span>
          <el-button size="small" @click="load">重试</el-button>
        </div>
        <ExplorerTable
          v-else
          :items="treeItems"
          :loading="treeLoading"
          :allow-download="allowDownload"
          @open="openNode"
          @download="downloadNode"
          @meta-needed="onMetaNeeded"
        />
      </div>

      <div v-else-if="mode === 'empty'" class="page-container">
        <EmptyState title="内容为空" description="该分支没有可显示的内容，请检查 gitage.config.json 的 path/index 配置。">
          <router-link :to="publicProjectPath(owner, repo, branchKey)">返回根目录</router-link>
        </EmptyState>
      </div>
    </template>

    <el-drawer v-model="recentDrawer" title="最近更新" size="min(880px, 92vw)" direction="rtl">
      <div v-if="recentLoading" class="loading-block">正在加载最近更新…</div>
      <EmptyState v-else-if="recentError" title="加载失败" :description="recentError" />
      <EmptyState v-else-if="recentItems.length === 0" title="暂无更新记录" description="当前文件元信息模式未启用，或该分支暂无可用提交记录。" />
      <ul v-else class="recent-list">
        <li v-for="item in recentItems" :key="item.path" class="recent-item">
          <button type="button" class="recent-link" :title="item.path" @click="openRecentItem(item)">
            <span class="recent-name" :title="item.name">{{ item.name }}</span>
            <span class="faint mono-text recent-path" :title="item.path">{{ item.path }}</span>
          </button>
          <div class="recent-msg" :title="item.meta.message">{{ item.meta.message || '（无提交信息）' }}</div>
          <div class="recent-meta">
            <span class="faint recent-author" :title="item.meta.user">{{ item.meta.user || '未知作者' }}</span>
            <UpdateBadge :date="item.meta.date" />
            <RelativeTime :date="item.meta.date" />
          </div>
        </li>
      </ul>
    </el-drawer>

    <VisibilityDialog
      v-if="manageableBinding"
      v-model="visibilityOpen"
      scope="me"
      :binding-id="manageableBinding.id"
      :binding-title="`${owner}/${repo}@${overview?.branch || ''}`"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import type {
  BranchOverview,
  CatalogNode,
  DeployStatus,
  FileContentResponse,
  FileMeta,
  MetaInfo,
  RecentItem,
  TreeNode,
} from '@/types'
import { ApiClientError, errorMessage } from '@/api/client'
import { getCatalog, getDeployStatus, getFileMeta, getMeta, getOverview, getRecentUpdates, getTree, listBindings, readFile } from '@/api'
import { buildRawUrl, encodePath, extname, publicProjectPath } from '@/utils/path'
import { hasSessionHint, useAuthStore } from '@/stores/auth'
import type { Binding } from '@/types'
import VisibilityDialog from '@/components/VisibilityDialog.vue'
import type { TocItem } from '@/utils/markdown'
import DeployBanner from '@/components/DeployBanner.vue'
import RelativeTime from '@/components/RelativeTime.vue'
import UpdateBadge from '@/components/UpdateBadge.vue'
import EmptyState from '@/components/EmptyState.vue'
import CatalogTree from '@/components/CatalogTree.vue'
import ExplorerTable from '@/components/ExplorerTable.vue'
import FilePreview from '@/components/FilePreview.vue'
import FileSearch from '@/components/FileSearch.vue'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()

const owner = computed(() => String(route.params.user || ''))
const repo = computed(() => String(route.params.project || ''))
const branchKey = computed(() => String(route.params.branch || ''))

const metaInfo = ref<MetaInfo | null>(null)
const defaultMeta: MetaInfo = {
  name: 'Gitage',
  description: '',
  kkFileViewUrl: '',
  enableFileInfo: false,
  fileInfoMode: 'off',
  features: {},
  version: '',
  allowDownload: false,
}

const overview = ref<BranchOverview | null>(null)
const mode = ref<'doc' | 'explorer' | 'file' | 'empty'>('doc')
const loading = ref(true)
const error = ref('')
const notFound = ref(false)
const forbidden = ref(false)
const unauthorized = ref(false)
const currentPath = ref('')
const allowDownload = computed(() => metaInfo.value?.allowDownload === true)
const manageableBinding = ref<Binding | null>(null)
const visibilityOpen = ref(false)

const file = ref<FileContentResponse | null>(null)
const fileError = ref('')
const toc = ref<TocItem[]>([])
const catalog = ref<CatalogNode[]>([])
const catalogLoading = ref(false)
const catalogOpen = ref(false)
const expanded = ref(false)

const treeItems = ref<TreeNode[]>([])
const treeLoading = ref(false)
const treeError = ref('')
const requestedMeta = new Set<string>()

const deployStatus = ref<DeployStatus>({ state: 'idle' })
let pollTimer: number | null = null
let lastDeployState: string = 'idle'
let activeBranchIdent = ''

function branchIdent(): string {
  return `${owner.value}||${repo.value}||${branchKey.value}`
}

function resetDeployStateIfBranchChanged() {
  const ident = branchIdent()
  if (ident === activeBranchIdent) return
  activeBranchIdent = ident
  lastDeployState = 'idle'
  deployStatus.value = { state: 'idle' }
}

const recentDrawer = ref(false)
const recentLoading = ref(false)
const recentError = ref('')
const recentItems = ref<RecentItem[]>([])

const docLayout = computed(() => {
  if (!file.value) return false
  return ['markdown', 'text', 'code'].includes(file.value.previewType)
})

const contentRoot = computed(() => overview.value?.pageConfig.contentRoot || '')

const latestCommit = computed(() => {
  const push = overview.value?.push
  if (!push) return null
  const hc = push.head_commit
  if (hc && typeof hc === 'object') {
    const msg = typeof hc.message === 'string' ? hc.message.split('\n')[0] : ''
    const author = hc.author?.name || hc.author?.username || ''
    if (msg || author) return { message: msg || '（无提交信息）', author: author || '未知作者' }
  }
  const commits = Array.isArray(push.commits) ? push.commits : []
  if (commits.length > 0) {
    const c = commits[commits.length - 1]
    const msg = typeof c.message === 'string' ? c.message.split('\n')[0] : ''
    const author = c.author?.name || c.author?.username || ''
    return { message: msg || '（无提交信息）', author: author || '未知作者' }
  }
  return null
})

const crumbSegments = computed(() => {
  if (!currentPath.value) return []
  const parts = currentPath.value.split('/').filter(Boolean)
  const out: { name: string; path: string }[] = []
  let acc = ''
  for (const p of parts) {
    acc = acc ? `${acc}/${p}` : p
    out.push({ name: p, path: acc })
  }
  return out
})

const currentEditUrl = computed(() => {
  if (!overview.value?.editUrlBase || mode.value !== 'file' || !currentPath.value) return ''
  return overview.value.editUrlBase + encodePath(currentPath.value)
})

const currentDownloadUrl = computed(() => {
  if (mode.value === 'file' && file.value) {
    const raw = file.value.rawUrl || buildRawUrl(owner.value, repo.value, branchKey.value, contentRoot.value, currentPath.value)
    return raw + (raw.includes('?') ? '&' : '?') + 'download=1'
  }
  return buildRawUrl(owner.value, repo.value, branchKey.value, contentRoot.value, currentPath.value, true)
})

const parentDirLink = computed(() => {
  if (!currentPath.value) return publicProjectPath(owner.value, repo.value, branchKey.value)
  const idx = currentPath.value.lastIndexOf('/')
  const dir = idx < 0 ? '' : currentPath.value.slice(0, idx)
  return publicProjectPath(owner.value, repo.value, branchKey.value, dir) + (dir ? '/' : '')
})

function routeRel(): string {
  const param = route.params.pathMatch
  if (Array.isArray(param)) return param.join('/')
  if (typeof param === 'string') return param
  return ''
}

function clearFileState() {
  file.value = null
  fileError.value = ''
  toc.value = []
  treeItems.value = []
  treeError.value = ''
  requestedMeta.clear()
}

async function load() {
  resetDeployStateIfBranchChanged()
  loading.value = true
  error.value = ''
  notFound.value = false
  forbidden.value = false
  unauthorized.value = false
  expanded.value = false
  catalogOpen.value = false
  clearFileState()
  try {
    if (!metaInfo.value) {
      metaInfo.value = await getMeta().catch(() => null)
    }
    const ov = await getOverview(owner.value, repo.value, branchKey.value)
    overview.value = ov
    pollDeploy().catch(() => undefined)
    startPolling()
    const rel = routeRel()
    if (!rel) {
      if (route.query.view !== 'dir' && ov.pageConfig.hasIndex && ov.pageConfig.index) {
        await loadFile(ov.pageConfig.index)
      } else {
        await loadExplorer('')
      }
      return
    }
    if (rel.endsWith('/')) {
      await loadExplorer(rel.replace(/\/+$/, ''))
      return
    }
    if (extname(rel)) {
      await loadFile(rel)
      return
    }
    // Ambiguous path: try directory first, then file without extension.
    try {
      await loadExplorer(rel)
    } catch (e) {
      if (e instanceof ApiClientError && e.status === 404) {
        await loadFile(rel)
      } else {
        throw e
      }
    }
  } catch (e) {
    if (e instanceof ApiClientError && e.status === 404) {
      notFound.value = true
      overview.value = null
    } else if (e instanceof ApiClientError && e.status === 403) {
      forbidden.value = true
      overview.value = null
    } else if (e instanceof ApiClientError && e.status === 401) {
      unauthorized.value = true
      overview.value = null
    } else {
      error.value = errorMessage(e)
    }
  } finally {
    loading.value = false
  }
}

async function loadManageableBinding() {
  manageableBinding.value = null
  if (!hasSessionHint()) return
  try {
    if (!auth.loaded) await auth.fetchMe()
    if (!auth.user) return
    const res = await listBindings('me', { owner: owner.value, repo: repo.value })
    const match = (res.items || []).find((b) => b.branchKey === branchKey.value)
    if (!match) return
    if (auth.isAdmin || match.ownerUserId === auth.user.id) manageableBinding.value = match
  } catch {
    manageableBinding.value = null
  }
}

async function loadCatalog() {
  catalogLoading.value = true
  try {
    const res = await getCatalog(owner.value, repo.value, branchKey.value)
    catalog.value = res.items
  } catch {
    catalog.value = []
  } finally {
    catalogLoading.value = false
  }
}

async function loadFile(rel: string) {
  currentPath.value = rel
  mode.value = 'file'
  try {
    const res = await readFile(owner.value, repo.value, branchKey.value, rel)
    file.value = res
    toc.value = []
    // Every preview type keeps the catalog sidebar so users can browse files.
    await loadCatalog()
  } catch (e) {
    if (e instanceof ApiClientError && e.status === 404) {
      throw e
    }
    if (e instanceof ApiClientError && e.status === 403) {
      forbidden.value = true
      overview.value = null
      return
    }
    if (e instanceof ApiClientError && e.status === 401) {
      unauthorized.value = true
      overview.value = null
      return
    }
    fileError.value = errorMessage(e)
  }
}

async function loadExplorer(dir: string) {
  currentPath.value = dir
  mode.value = 'explorer'
  treeLoading.value = true
  requestedMeta.clear()
  try {
    const res = await getTree(owner.value, repo.value, branchKey.value, dir)
    treeItems.value = res.items
    // Auto-load metadata for visible rows in batches.
    onMetaNeeded(res.items.filter((i) => i.type === 'file' && !i.meta?.date).map((i) => i.path))
  } catch (e) {
    if (e instanceof ApiClientError && e.status === 404) {
      // Directory does not exist; let caller decide.
      throw e
    }
    if (e instanceof ApiClientError && e.status === 403) {
      forbidden.value = true
      overview.value = null
      return
    }
    if (e instanceof ApiClientError && e.status === 401) {
      unauthorized.value = true
      overview.value = null
      return
    }
    treeError.value = errorMessage(e)
  } finally {
    treeLoading.value = false
  }
}

async function onMetaNeeded(paths: string[]) {
  if (!overview.value || !metaInfo.value || metaInfo.value.fileInfoMode === 'off') return
  const missing = paths.filter((p) => p && !requestedMeta.has(p))
  if (missing.length === 0) return
  for (const p of missing) requestedMeta.add(p)
  const chunks: string[][] = []
  for (let i = 0; i < missing.length; i += 50) chunks.push(missing.slice(i, i + 50))
  const merged: Record<string, FileMeta> = {}
  for (const chunk of chunks) {
    try {
      const res = await getFileMeta(owner.value, repo.value, branchKey.value, chunk)
      for (const item of res.items) merged[item.path] = item.meta
    } catch {
      // Silent failure: rows keep em-dash placeholders.
    }
  }
  if (Object.keys(merged).length === 0) return
  treeItems.value = treeItems.value.map((item) => {
    if (item.type === 'file' && merged[item.path]) return { ...item, meta: merged[item.path] }
    return item
  })
}

function openNode(node: TreeNode) {
  if (node.type === 'dir') {
    router.push(publicProjectPath(owner.value, repo.value, branchKey.value, node.path) + '/')
  } else {
    router.push(publicProjectPath(owner.value, repo.value, branchKey.value, node.path))
  }
}

function downloadNode(node: TreeNode) {
  if (!allowDownload.value) return
  const url = buildRawUrl(owner.value, repo.value, branchKey.value, contentRoot.value, node.path, true)
  window.open(url, '_blank', 'noopener')
}

function onCatalogSelect(path: string) {
  catalogOpen.value = false
  router.push(publicProjectPath(owner.value, repo.value, branchKey.value, path))
}

function toggleExpanded() {
  expanded.value = !expanded.value
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && expanded.value) {
    expanded.value = false
  }
}

function onToc(items: TocItem[]) {
  toc.value = items
}

function scrollToHeading(id: string) {
  const el = document.getElementById(id)
  if (el) el.scrollIntoView({ behavior: 'smooth', block: 'start' })
}

async function openRecent() {
  recentDrawer.value = true
  recentLoading.value = true
  recentError.value = ''
  try {
    const res = await getRecentUpdates(owner.value, repo.value, branchKey.value, 50)
    recentItems.value = res.items
  } catch (e) {
    recentError.value = errorMessage(e)
  } finally {
    recentLoading.value = false
  }
}

function openRecentItem(item: RecentItem) {
  recentDrawer.value = false
  router.push(publicProjectPath(owner.value, repo.value, branchKey.value, item.path))
}

async function pollDeploy() {
  if (!owner.value || !repo.value || !branchKey.value) return
  const ident = branchIdent()
  try {
    const st = await getDeployStatus(owner.value, repo.value, branchKey.value)
    // Ignore responses that arrive after navigating to a different branch/project.
    if (ident !== activeBranchIdent || ident !== branchIdent()) return
    const prev = lastDeployState
    deployStatus.value = st
    lastDeployState = st.state
    if ((prev === 'queued' || prev === 'running') && st.state === 'idle') {
      // Deployment finished: refresh content.
      load()
    }
  } catch {
    // ignore polling errors
  }
}

function startPolling() {
  if (pollTimer !== null) return
  pollTimer = window.setInterval(() => {
    if (document.visibilityState === 'visible') pollDeploy()
  }, 5000)
}

function stopPolling() {
  if (pollTimer !== null) {
    window.clearInterval(pollTimer)
    pollTimer = null
  }
}

onMounted(() => {
  window.addEventListener('keydown', onKeydown)
  load()
  loadManageableBinding()
})

onBeforeUnmount(() => {
  stopPolling()
  window.removeEventListener('keydown', onKeydown)
  document.body.style.overflow = ''
})

watch(expanded, (active) => {
  document.body.style.overflow = active ? 'hidden' : ''
})

watch(
  () => [route.params.user, route.params.project, route.params.branch, route.params.pathMatch, route.query.view],
  () => {
    load()
    loadManageableBinding()
  },
  { deep: true },
)
</script>

<style scoped>
.branch-page {
  max-width: 100%;
}
.branch-bar {
  background: var(--surface);
  border-bottom: 1px solid var(--border);
  position: sticky;
  top: 52px;
  z-index: 20;
}
.branch-bar-inner {
  width: 100%;
  margin: 0;
  padding: 8px 24px;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 6px 16px;
}
.branch-ident {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  font-size: 13.5px;
  min-width: 0;
  max-width: 100%;
}
.repo-name {
  color: var(--text);
  max-width: min(340px, 60vw);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.repo-name.strong {
  font-weight: 600;
}
.sep {
  color: var(--text-faint);
}
.branch-tag {
  background: var(--surface-muted);
  border: 1px solid var(--border);
  border-radius: var(--radius-sm);
  padding: 1px 6px;
  font-size: 12px;
  color: var(--text-muted);
  max-width: min(260px, 55vw);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.external-link {
  font-size: 12.5px;
  margin-left: 4px;
}
.branch-meta {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  font-size: 12.5px;
}
.commit-msg {
  max-width: min(320px, 60vw);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--text-muted);
}
.commit-author {
  max-width: min(180px, 40vw);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.current-path-text {
  max-width: 100%;
  overflow-wrap: anywhere;
}
.page-container > .info-banner {
  margin-top: 12px;
}

/* Doc layout */
.doc-layout {
  max-width: none;
  width: 100%;
  margin: 0;
  padding: 20px 24px;
  display: grid;
  grid-template-columns: 320px minmax(0, 1fr) 280px;
  gap: 24px;
  align-items: start;
}
.doc-layout.no-toc {
  grid-template-columns: 320px minmax(0, 1fr);
}
.doc-main :deep(.markdown-body) {
  max-width: none;
  width: 100%;
}
.catalog-pane {
  position: sticky;
  top: 112px;
  max-height: calc(100vh - 132px);
  overflow: auto;
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  padding: 10px;
}
.pane-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 12px;
  font-weight: 600;
  color: var(--text-muted);
  padding: 0 4px 6px;
  margin-bottom: 4px;
  border-bottom: 1px solid var(--border);
}
.pane-close {
  display: none;
  background: transparent;
  border: none;
  color: var(--primary);
  font-size: 12px;
  cursor: pointer;
}
.pane-empty {
  padding: 12px 4px;
}
.pane-search {
  margin-bottom: 6px;
}
.catalog-scroll {
  padding-top: 4px;
}
.mobile-pane-bar {
  display: none;
}
.mobile-pane-bar > span {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.doc-main {
  min-width: 0;
}
.doc-main.expanded {
  position: fixed;
  inset: 0;
  z-index: 100;
  overflow: auto;
  background: var(--surface);
  max-width: none;
  padding: 0 24px 28px;
}
.doc-main.expanded .doc-file-head {
  position: sticky;
  top: 0;
  z-index: 2;
  background: var(--surface);
  padding: 14px 0 12px;
  margin-bottom: 18px;
  border-bottom: 1px solid var(--border);
}
.doc-main.expanded :deep(.markdown-body) {
  max-width: none;
  width: 100%;
  margin: 0;
}
.doc-main.expanded :deep(.file-text) {
  max-width: none;
  margin: 0;
}
.doc-main.expanded :deep(.code-view),
.doc-main.expanded :deep(.media-wrap),
.doc-main.expanded :deep(.kk-wrap),
.doc-main.expanded :deep(.pdf-viewer) {
  max-width: none;
  margin-left: 0;
  margin-right: 0;
}
.doc-main.expanded :deep(.preview-image) {
  max-width: 100%;
  height: auto;
}
.doc-file-head {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 16px;
  margin-bottom: 16px;
  flex-wrap: wrap;
}
.doc-file-title {
  min-width: 0;
}
.doc-file-title .page-title {
  font-size: 22px;
  margin-bottom: 4px;
  overflow-wrap: anywhere;
}
.doc-file-sub {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  font-size: 12.5px;
}
.commit-inline {
  color: var(--text-muted);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: min(420px, 70vw);
}
.doc-file-actions {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
}
.toc-pane {
  position: sticky;
  top: 112px;
  max-height: calc(100vh - 132px);
  overflow: auto;
  font-size: 12.5px;
  border-left: 1px solid var(--border);
  padding-left: 14px;
}
.toc-title {
  font-weight: 600;
  color: var(--text-muted);
  font-size: 12px;
  margin-bottom: 6px;
}
.toc-list {
  list-style: none;
  margin: 0;
  padding: 0;
}
.toc-list li {
  margin: 3px 0;
}
.toc-list a {
  color: var(--text-muted);
  text-decoration: none;
}
.toc-list a:hover {
  color: var(--primary);
  text-decoration: underline;
}
.toc-level-2 {
  padding-left: 10px;
}
.toc-level-3 {
  padding-left: 20px;
}
.toc-level-4,
.toc-level-5,
.toc-level-6 {
  padding-left: 28px;
}
.toc-mobile {
  display: none;
}

/* Explorer */
.explorer-head {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 12px;
  margin-bottom: 12px;
  flex-wrap: wrap;
}
.explorer-head-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  justify-content: flex-end;
}
.explorer-search {
  width: min(280px, 100%);
}
.explorer-page.is-expanded {
  position: fixed;
  inset: 0;
  z-index: 100;
  max-width: none;
  margin: 0;
  overflow: auto;
  background: var(--surface);
  padding: 20px 24px 28px;
}
.explorer-page.is-expanded .explorer-head {
  position: sticky;
  top: 0;
  z-index: 2;
  background: var(--surface);
  padding: 12px 0;
  margin-bottom: 12px;
  border-bottom: 1px solid var(--border);
}
.branch-inline {
  font-size: 13px;
  color: var(--text-muted);
  font-weight: 400;
  border: 1px solid var(--border);
  border-radius: var(--radius-sm);
  padding: 1px 6px;
  vertical-align: middle;
}
.breadcrumbs {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px;
  font-size: 13px;
  color: var(--text-muted);
  min-width: 0;
  max-width: 100%;
}
.breadcrumbs a,
.current-crumb {
  max-width: min(280px, 70vw);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.current-crumb {
  color: var(--text);
  font-weight: 500;
}
.not-found-block {
  padding: 32px 0;
}

/* Recent drawer */
.recent-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 0;
}
@media (min-width: 720px) {
  .recent-list {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    column-gap: 20px;
  }
}
.recent-item {
  padding: 10px 0;
  border-bottom: 1px solid var(--border);
  min-width: 0;
}
.recent-link {
  appearance: none;
  background: transparent;
  border: none;
  padding: 0;
  text-align: left;
  cursor: pointer;
  display: flex;
  flex-direction: column;
  gap: 1px;
  font: inherit;
  color: var(--text);
  width: 100%;
}
.recent-link:hover .recent-name {
  color: var(--primary);
  text-decoration: underline;
}
.recent-name {
  font-weight: 500;
  font-size: 13.5px;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.recent-path {
  font-size: 11.5px;
  overflow-wrap: anywhere;
  max-width: 100%;
}
.recent-msg {
  margin-top: 4px;
  font-size: 13px;
  color: var(--text-muted);
  overflow-wrap: anywhere;
  word-break: break-word;
  display: -webkit-box;
  -webkit-line-clamp: 3;
  -webkit-box-orient: vertical;
  overflow: hidden;
}
.recent-meta {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 3px;
  flex-wrap: wrap;
  min-width: 0;
}
.recent-author {
  max-width: 100%;
  overflow-wrap: anywhere;
}

@media (max-width: 1199px) {
  .doc-layout,
  .doc-layout.no-toc {
    grid-template-columns: 280px minmax(0, 1fr);
  }
  .toc-pane {
    display: none;
  }
  .toc-mobile {
    display: flex;
    flex-wrap: wrap;
    gap: 6px 12px;
    margin-top: 20px;
    padding-top: 12px;
    border-top: 1px solid var(--border);
    font-size: 12.5px;
  }
}

@media (max-width: 899px) {
  .doc-layout,
  .doc-layout.no-toc {
    grid-template-columns: minmax(0, 1fr);
    padding: 16px;
    gap: 12px;
  }
  .doc-main.expanded {
    padding: 0 14px 20px;
  }
  .doc-main.expanded .doc-file-head {
    padding: 12px 0 10px;
  }
  .explorer-page.is-expanded {
    padding: 14px;
  }
  .explorer-head {
    align-items: stretch;
  }
  .explorer-head-actions {
    width: 100%;
    justify-content: flex-start;
  }
  .explorer-search {
    width: 100%;
  }
  .mobile-pane-bar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    order: -1;
  }
  .catalog-pane {
    display: none;
    position: fixed;
    top: 0;
    left: 0;
    bottom: 0;
    width: min(84vw, 320px);
    max-height: none;
    z-index: 50;
    box-shadow: 0 8px 24px rgba(24, 24, 27, 0.18);
    border-radius: 0;
  }
  .catalog-pane.open {
    display: block;
  }
  .pane-close {
    display: inline-flex;
  }
  .branch-bar-inner {
    padding: 8px 16px;
  }
  .commit-msg {
    max-width: 180px;
  }
}
</style>
