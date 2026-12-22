<template>
  <div>
    <div class="admin-view-head actions-only">
      <el-button v-if="canMutate" type="primary" @click="openCreate">新增仓库绑定</el-button>
    </div>

    <div v-if="blockedReason" class="warning-alert" role="status">
      <span>{{ blockedReason }}</span>
    </div>

    <div v-if="error" class="error-alert">
      <span>{{ error }}</span>
      <el-button size="small" @click="load">重试</el-button>
    </div>

    <div v-if="loading" class="loading-block">正在加载仓库绑定…</div>
    <EmptyState v-else-if="items.length === 0" title="还没有仓库绑定" :description="canMutate ? '先创建平台凭据，再绑定仓库并注册 Webhook。' : blockedReason || '当前账号没有可见的仓库绑定。'">
      <el-button v-if="canMutate" type="primary" @click="openCreate">新增仓库绑定</el-button>
    </EmptyState>
    <div v-else class="table-wrap">
      <el-table :data="items" style="width: 100%">
        <el-table-column label="仓库" min-width="180" show-overflow-tooltip>
          <template #default="{ row }">
            <span class="mono-text">{{ row.owner }}/{{ row.repo }}</span>
          </template>
        </el-table-column>
        <el-table-column label="分支" min-width="130">
          <template #default="{ row }">
            <span class="mono-text branch-cell" :title="row.branch">{{ row.branch }}</span>
            <div v-if="row.branchKey !== row.branch" class="faint mono-text branch-cell" :title="row.branchKey">路径：{{ row.branchKey }}</div>
          </template>
        </el-table-column>
        <el-table-column label="占用空间" width="120" align="right">
          <template #default="{ row }">
            <span
              class="mono-text"
              :title="`已发布内容 ${formatSize(row.contentSizeBytes || 0)} · 检出缓存 ${formatSize(row.checkoutSizeBytes || 0)}`"
            >{{ row.sizeBytes ? formatSize(row.sizeBytes) : '0 B' }}</span>
          </template>
        </el-table-column>
        <el-table-column label="凭据" min-width="160">
          <template #default="{ row }">
            <div class="cell-ellipsis" :title="row.credentialName || row.credentialId">{{ row.credentialName || row.credentialId }}</div>
            <div class="faint">{{ row.platform }}<span v-if="row.credentialEnabled === false"> · 凭据已禁用</span></div>
          </template>
        </el-table-column>
        <el-table-column label="Hook" min-width="180">
          <template #default="{ row }">
            <template v-if="row.webhookId">
              <span class="status-pill status-success"><span class="dot"></span>已注册</span>
              <div class="faint mono-text">ID: {{ row.webhookId }}</div>
            </template>
            <span v-else class="status-pill"><span class="dot"></span>未注册</span>
          </template>
        </el-table-column>
        <el-table-column label="可见性" width="120">
          <template #default="{ row }">
            <span class="badge" :class="visibilityBadge(row.visibility)" :title="visibilityHint(row.visibility)">{{ visibilityLabel(row.visibility) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="自动部署" width="90">
          <template #default="{ row }">
            <span v-if="row.autoDeploy" class="badge badge-7d">开启</span>
            <span v-else class="badge badge-muted">关闭</span>
          </template>
        </el-table-column>
        <el-table-column v-if="scope === 'admin'" label="归属" width="110" show-overflow-tooltip>
          <template #default="{ row }">{{ row.ownerUsername || (row.ownerUserId ? '用户创建' : '系统') }}</template>
        </el-table-column>
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <span v-if="row.enabled && row.credentialEnabled !== false" class="badge badge-7d">启用</span>
            <span v-else class="badge badge-muted">{{ row.enabled ? '凭据禁用' : '禁用' }}</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="380" fixed="right">
          <template #default="{ row }">
            <div class="actions-row">
              <el-button size="small" :disabled="!canMutate || row.credentialEnabled === false" :loading="busyId === row.id" @click="onRegisterHook(row)">{{ row.webhookId ? '更新 Hook' : '注册 Hook' }}</el-button>
              <el-button v-if="row.webhookId && canMutate" size="small" :disabled="busyId === row.id" @click="onDeleteHook(row)">删除 Hook</el-button>
              <el-button size="small" @click="onViewConfig(row)">查看配置</el-button>
              <el-button size="small" :title="`在新窗口打开项目页面：${row.owner}/${row.repo}@${row.branch}`" @click="openProjectPage(row)">打开站点</el-button>
              <el-button v-if="canManageVisibility(row)" size="small" @click="openVisibility(row)">可见性</el-button>
              <el-button size="small" type="primary" plain :disabled="!canMutate || !row.enabled || row.credentialEnabled === false" @click="onDeploy(row)">手动部署</el-button>
              <el-button v-if="canMutate" size="small" @click="openEdit(row)">编辑</el-button>
              <el-button v-if="scope === 'admin' && auth.canWriteAdmin" size="small" @click="openTransfer(row)">转移</el-button>
              <el-button v-if="canMutate" size="small" type="danger" link @click="openUnlink(row)">解绑</el-button>
            </div>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <!-- Create dialog -->
    <el-dialog v-model="createOpen" title="新增仓库绑定" width="min(580px, 94vw)">
      <el-form label-position="top" @submit.prevent>
        <el-form-item label="平台凭据" required>
          <el-select v-model="createForm.credentialId" placeholder="选择凭据" style="width: 100%" @change="onCredentialChange">
            <el-option v-for="c in credentials" :key="c.id" :label="`${c.name}（${c.platform} · ${c.baseUrl}）`" :value="c.id" />
          </el-select>
          <div v-if="credentials.length === 0" class="faint">还没有凭据，请先到「{{ scope === 'admin' ? '全部凭据' : '我的凭据' }}」页面创建。</div>
        </el-form-item>

        <el-form-item label="仓库来源">
          <el-radio-group v-model="createForm.source" @change="onSourceChange">
            <el-radio-button value="platform">从平台选择</el-radio-button>
            <el-radio-button value="manual">手动输入</el-radio-button>
          </el-radio-group>
          <div class="faint source-hint">
            {{ createForm.source === 'platform' ? '自动加载该凭据可访问的仓库与分支；若仓库不在列表中，可切换为手动输入。' : '手动填写 owner / repo / 分支，适合列表未返回或自定义分支。' }}
          </div>
        </el-form-item>

        <template v-if="createForm.source === 'platform'">
          <el-form-item label="选择仓库">
            <el-select-v2
              v-model="selectedRepoFullName"
              :options="repoSelectOptions"
              filterable
              clearable
              :loading="reposLoading"
              :filter-method="filterRepos"
              :item-height="34"
              :height="288"
              popper-class="repo-select-popper"
              no-data-text="没有可访问的仓库"
              no-match-text="没有匹配的仓库，请调整关键词"
              placeholder="选择该凭据有权限的仓库"
              style="width: 100%"
              @change="onRepoSelect"
            >
              <template #loading>
                <span>正在加载仓库列表…</span>
              </template>
              <template #empty>
                <span>{{ repoEmptyText }}</span>
              </template>
              <template #default="{ item }">
                <div class="repo-option">
                  <span class="mono-text repo-option-name" :title="item.label">{{ item.label }}</span>
                  <span v-if="item.private" class="badge badge-24h repo-option-badge">私有</span>
                  <span v-if="item.description" class="faint repo-option-desc" :title="item.description">{{ item.description }}</span>
                </div>
              </template>
            </el-select-v2>
            <div v-if="!createForm.credentialId" class="faint source-hint">请先选择平台凭据。</div>
            <div v-else-if="reposLoading" class="faint source-hint" role="status">正在加载仓库列表…</div>
            <div v-else-if="reposError" class="error-alert repo-error" role="alert">
              <span>仓库加载失败：{{ reposError }}（可切换为「手动输入」）</span>
              <el-button size="small" @click="loadRepos()">重试</el-button>
            </div>
            <div v-else-if="reposLoadedFor === createForm.credentialId && repos.length === 0" class="faint source-hint">
              {{ reposWarnings.length > 0 ? '该凭据下没有可绑定的仓库（部分仓库暂不支持，详见下方提示）。' : '该凭据下没有可访问的仓库，可点击重试或切换为「手动输入」。' }}
              <el-button size="small" link type="primary" @click="loadRepos()">重试</el-button>
            </div>
            <div v-else-if="reposLoadedFor === createForm.credentialId && repos.length > 0" class="faint source-hint repo-count-hint" role="status">
              共 {{ repos.length }} 个仓库，可输入名称或描述筛选
              <template v-if="repoQuery.trim()">（当前匹配 {{ repoSelectOptions.length }} 个）</template>
            </div>
            <div v-if="reposLoadedFor === createForm.credentialId && reposTruncated" class="warning-alert repo-warning" role="status">
              <span>仓库列表已达到分页上限，仅显示前 {{ repos.length }} 条，可能还有更多仓库未列出；可切换为「手动输入」直接填写 owner / repo。</span>
            </div>
            <div v-if="reposLoadedFor === createForm.credentialId && reposWarnings.length > 0" class="warning-alert repo-warning" role="status">
              <span v-for="(w, idx) in reposWarnings" :key="idx" class="repo-warning-line">{{ w }}</span>
            </div>
          </el-form-item>

          <el-form-item label="仓库 owner" required>
            <el-input v-model="createForm.owner" placeholder="例如 teamcity" />
          </el-form-item>
          <el-form-item label="仓库名 repo" required>
            <el-input v-model="createForm.repo" placeholder="例如 docs" />
          </el-form-item>
          <el-form-item label="分支" required>
            <el-select-v2
              v-model="createForm.branch"
              :options="branchSelectOptions"
              filterable
              allow-create
              default-first-option
              :loading="branchesLoading"
              :item-height="34"
              :height="240"
              no-data-text="未获取到分支列表，可直接输入分支名"
              no-match-text="无匹配分支，按回车直接使用输入的分支名"
              placeholder="选择或输入分支"
              style="width: 100%"
            >
              <template #loading>
                <span>正在加载分支列表…</span>
              </template>
              <template #default="{ item }">
                <span class="mono-text">{{ item.label }}</span>
                <span v-if="item.default" class="badge badge-7d branch-option-default">默认</span>
              </template>
            </el-select-v2>
            <div v-if="branchesLoading" class="faint source-hint" role="status">正在加载分支列表…</div>
            <div v-else-if="branchesError" class="error-alert repo-error" role="alert">
              <span>分支加载失败：{{ branchesError }}（可直接输入分支名）</span>
              <el-button size="small" @click="loadBranches()">重试</el-button>
            </div>
            <div v-else-if="branchesLoadedFor && branches.length === 0" class="faint source-hint">
              未获取到分支列表，可直接输入分支名（支持 feature/x 多级分支）。
            </div>
            <div v-else class="faint source-hint">支持直接输入多级分支，例如 feature/x。</div>
            <div v-if="branchesLoadedFor && branchesTruncated" class="warning-alert repo-warning" role="status">
              <span>分支列表已达到分页上限，仅显示前 {{ branches.length }} 条，可能还有更多分支未列出；可直接输入分支名。</span>
            </div>
          </el-form-item>
        </template>

        <template v-else>
          <el-form-item label="仓库 owner" required>
            <el-input v-model="createForm.owner" placeholder="例如 teamcity" />
          </el-form-item>
          <el-form-item label="仓库名 repo" required>
            <el-input v-model="createForm.repo" placeholder="例如 docs" />
          </el-form-item>
          <el-form-item label="分支" required>
            <el-input v-model="createForm.branch" placeholder="master（支持 feature/x 多级分支）" />
          </el-form-item>
        </template>

        <el-form-item label="内容可见性">
          <el-select v-model="createForm.visibility" style="width: 100%">
            <el-option label="公开（所有人）" value="public" />
            <el-option label="任意登录用户" value="logged_in" />
            <el-option label="仅所有者、管理员与授权用户" value="restricted" />
            <el-option label="仅管理员" value="admin_only" />
          </el-select>
          <div class="faint source-hint">创建后所有者可在「可见性」中维护授权用户列表。</div>
        </el-form-item>
        <el-form-item>
          <el-checkbox v-model="createForm.autoDeploy">启用自动部署（Webhook 推送时自动部署）</el-checkbox>
        </el-form-item>
        <el-form-item>
          <el-checkbox v-model="createForm.registerHook">保存后立即在平台幂等注册 Webhook</el-checkbox>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="createOpen = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="submitCreate">保存</el-button>
      </template>
    </el-dialog>

    <!-- Edit dialog -->
    <el-dialog v-model="editOpen" title="编辑仓库绑定" width="min(480px, 94vw)">
      <el-form label-position="top" @submit.prevent>
        <el-form-item label="平台凭据">
          <el-select v-model="editForm.credentialId" style="width: 100%">
            <el-option v-for="c in credentials" :key="c.id" :label="`${c.name}（${c.platform}）`" :value="c.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="分支">
          <el-input v-model="editForm.branch" />
        </el-form-item>
        <el-form-item>
          <el-checkbox v-model="editForm.enabled">启用该仓库绑定（禁用后 Webhook 不会入队）</el-checkbox>
        </el-form-item>
        <el-form-item>
          <el-checkbox v-model="editForm.autoDeploy">启用自动部署（关闭后仅允许手动部署，Webhook 推送被忽略）</el-checkbox>
        </el-form-item>
        <el-form-item label="内容可见性">
          <el-select v-model="editForm.visibility" style="width: 100%">
            <el-option label="公开（所有人）" value="public" />
            <el-option label="任意登录用户" value="logged_in" />
            <el-option label="仅所有者、管理员与授权用户" value="restricted" />
            <el-option label="仅管理员" value="admin_only" />
          </el-select>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="editOpen = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="submitEdit">保存</el-button>
      </template>
    </el-dialog>

    <!-- Unlink dialog -->
    <el-dialog v-model="unlinkOpen" title="解绑仓库" width="min(460px, 94vw)">
      <p>确认解绑 <span class="mono-text">{{ unlinkTarget?.owner }}/{{ unlinkTarget?.repo }}@{{ unlinkTarget?.branch }}</span>？</p>
      <p class="faint">解绑会删除本地绑定与关联部署任务记录，已部署的静态内容仍保留在 projects 目录中。</p>
      <el-checkbox v-model="unlinkDeleteHook" :disabled="!unlinkTarget?.webhookId">同时删除平台侧的 Webhook</el-checkbox>
      <template #footer>
        <el-button @click="unlinkOpen = false">取消</el-button>
        <el-button type="danger" :loading="saving" @click="submitUnlink">确认解绑</el-button>
      </template>
    </el-dialog>

    <!-- Config dialog -->
    <el-dialog v-model="configOpen" title="gitage.config.json（只读）" width="min(640px, 94vw)">
      <div v-if="configLoading" class="loading-block">加载中…</div>
      <template v-else>
        <p class="hint">来源：{{ configSourceLabel }}。该文件在仓库根目录维护，控制台不提供在线编辑。</p>
        <pre class="config-pre">{{ configRaw || '（未找到配置文件，将使用默认配置）' }}</pre>
      </template>
      <template #footer>
        <el-button @click="configOpen = false">关闭</el-button>
      </template>
    </el-dialog>

    <!-- Hook registered dialog -->
    <el-dialog v-model="secretOpen" title="Webhook 已注册" width="min(560px, 94vw)">
      <div class="secret-once">
        <strong>平台 Hook 已自动写入 Secret，服务端也已加密保存，无需手动记录。</strong>
        以下内容仅供手动配置平台 Hook 或排障时参考：
        <div style="margin-top: 8px"><code>{{ secretValue }}</code></div>
      </div>
      <p class="faint">回调地址：{{ secretHookUrl }}</p>
      <template #footer>
        <el-button type="primary" @click="secretOpen = false">关闭</el-button>
      </template>
    </el-dialog>

    <!-- Transfer dialog (admin) -->
    <el-dialog v-model="transferOpen" title="转移仓库归属" width="min(460px, 94vw)">
      <p>将 <span class="mono-text">{{ transferTarget?.owner }}/{{ transferTarget?.repo }}@{{ transferTarget?.branch }}</span> 转移给其他用户，现有部署记录保持不变。</p>
      <el-select
        v-model="transferUsername"
        filterable
        remote
        :remote-method="searchTransferUsers"
        :loading="transferSearching"
        placeholder="按用户名搜索目标用户"
        style="width: 100%"
      >
        <el-option v-for="u in transferOptions" :key="u.id" :label="`${u.username}${u.displayName ? `（${u.displayName}）` : ''}`" :value="u.username" />
      </el-select>
      <template #footer>
        <el-button @click="transferOpen = false">取消</el-button>
        <el-button type="primary" :loading="saving" :disabled="!transferUsername" @click="submitTransfer">确认转移</el-button>
      </template>
    </el-dialog>

    <VisibilityDialog
      v-if="visibilityTarget"
      v-model="visibilityOpen"
      :scope="scope"
      :binding-id="visibilityTarget.id"
      :binding-title="`${visibilityTarget.owner}/${visibilityTarget.repo}@${visibilityTarget.branch}`"
      @saved="load"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import type { Binding, Credential, CredentialBranch, CredentialRepo, UserOption, Visibility } from '@/types'
import type { Scope } from '@/api'
import {
  adminTransferBinding,
  createBinding,
  deleteBinding,
  deleteHook,
  deployBinding,
  getBindingConfig,
  listBindings,
  listCredentialBranches,
  listCredentialRepos,
  listCredentials,
  registerHook,
  searchUsers,
  updateBinding,
} from '@/api'
import { errorMessage } from '@/api/client'
import { publicProjectPath } from '@/utils/path'
import { formatSize } from '@/utils/time'
import EmptyState from '@/components/EmptyState.vue'
import VisibilityDialog from '@/components/VisibilityDialog.vue'
import { useAuthStore } from '@/stores/auth'
import { useMetaStore } from '@/stores/meta'

const props = defineProps<{ scope: Scope }>()
const auth = useAuthStore()
const meta = useMetaStore()

const blockedReason = computed(() => {
  if (auth.isAuditor) return '只读审计员仅可查看，不能创建、修改、解绑或部署仓库绑定。'
  if (props.scope === 'admin') return ''
  if (!meta.userFeaturesEnabled && !auth.isAdmin) return '管理员已关闭平台功能，非管理员暂不可创建凭据、仓库绑定或手动部署。'
  if (auth.user && auth.user.role === 'user' && !auth.user.trusted) return '当前账号未获得平台功能权限（可信用户），请联系管理员授权。'
  return ''
})
const canMutate = computed(() => !blockedReason.value)

function visibilityLabel(v: string): string {
  return { public: '公开', logged_in: '登录可见', restricted: '指定用户', admin_only: '仅管理员' }[v] || v || '公开'
}
function visibilityHint(v: string): string {
  return {
    public: '任何访客均可查看',
    logged_in: '任意登录用户可查看',
    restricted: '仅所有者、管理员与授权用户可查看',
    admin_only: '仅管理员可查看',
  }[v] || ''
}
function visibilityBadge(v: string): string {
  if (v === 'public') return 'badge-7d'
  if (v === 'admin_only') return 'badge-24h'
  return 'badge-muted'
}
function canManageVisibility(row: Binding): boolean {
  if (auth.isAuditor) return false
  if (auth.isAdmin) return true
  return !!auth.user && row.ownerUserId === auth.user.id
}

const items = ref<Binding[]>([])
const credentials = ref<Credential[]>([])
const loading = ref(true)
const error = ref('')
const saving = ref(false)
const busyId = ref('')

const createOpen = ref(false)
const createForm = reactive({
  credentialId: '',
  source: 'platform' as 'platform' | 'manual',
  owner: '',
  repo: '',
  branch: 'master',
  registerHook: true,
  visibility: 'public' as Visibility,
  autoDeploy: true,
})

const selectedRepoFullName = ref('')
const repos = ref<CredentialRepo[]>([])
const reposLoading = ref(false)
const reposError = ref('')
const reposLoadedFor = ref('')
const reposTruncated = ref(false)
const reposWarnings = ref<string[]>([])
const repoQuery = ref('')
const branches = ref<CredentialBranch[]>([])
const branchesLoading = ref(false)
const branchesError = ref('')
const branchesLoadedFor = ref('')
const branchesTruncated = ref(false)
let reposReqSeq = 0
let branchesReqSeq = 0

// el-select-v2 uses virtual scrolling for large repository lists. Its
// filter-method is a hook (not a predicate): we filter the option list here and
// expose the resulting options while keeping fullName as the value/label.
const repoSelectOptions = computed(() => {
  const q = repoQuery.value.trim().toLowerCase()
  const list = q
    ? repos.value.filter((r) =>
        [r.fullName, r.owner, r.repo, r.description].some((v) => (v || '').toLowerCase().includes(q)),
      )
    : repos.value
  return list.map((r) => ({
    value: r.fullName,
    label: r.fullName,
    private: r.private,
    description: r.description || '',
  }))
})

const repoEmptyText = computed(() => {
  if (repos.value.length === 0) return '没有可访问的仓库'
  return repoQuery.value.trim() ? '没有匹配的仓库，请调整关键词' : '没有可访问的仓库'
})

const branchSelectOptions = computed(() => {
  const options = branches.value.map((b) => ({ value: b.name, label: b.name, default: !!b.default }))
  if (createForm.branch && !options.some((o) => o.value === createForm.branch)) {
    options.unshift({ value: createForm.branch, label: createForm.branch, default: false })
  }
  return options
})

function filterRepos(query: string) {
  repoQuery.value = query || ''
}

const editOpen = ref(false)
const editId = ref('')
const editForm = reactive({ credentialId: '', branch: '', enabled: true, autoDeploy: true, visibility: 'public' as Visibility })

const visibilityOpen = ref(false)
const visibilityTarget = ref<Binding | null>(null)

const transferOpen = ref(false)
const transferTarget = ref<Binding | null>(null)
const transferUsername = ref('')
const transferOptions = ref<UserOption[]>([])
const transferSearching = ref(false)

const unlinkOpen = ref(false)
const unlinkTarget = ref<Binding | null>(null)
const unlinkDeleteHook = ref(false)

const configOpen = ref(false)
const configLoading = ref(false)
const configRaw = ref('')
const configSource = ref('')

const secretOpen = ref(false)
const secretValue = ref('')
const secretHookUrl = ref('')

const configSourceLabel = computed(() => {
  switch (configSource.value) {
    case 'deployed':
      return '已部署分支目录'
    case 'platform':
      return 'Git 平台 API（当前分支）'
    case 'default':
      return '默认配置'
    default:
      return configSource.value || '—'
  }
})

async function load() {
  loading.value = true
  error.value = ''
  try {
    const [b, c] = await Promise.all([listBindings(props.scope), listCredentials(props.scope)])
    items.value = b.items
    credentials.value = c.items
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

function resetBranches() {
  branchesReqSeq++
  branches.value = []
  branchesError.value = ''
  branchesLoading.value = false
  branchesLoadedFor.value = ''
  branchesTruncated.value = false
}

function resetRepoDiscovery() {
  reposReqSeq++
  selectedRepoFullName.value = ''
  repos.value = []
  reposError.value = ''
  reposLoading.value = false
  reposLoadedFor.value = ''
  reposTruncated.value = false
  reposWarnings.value = []
  repoQuery.value = ''
  resetBranches()
}

function openCreate() {
  resetRepoDiscovery()
  createForm.credentialId = credentials.value[0]?.id || ''
  createForm.source = 'platform'
  createForm.owner = ''
  createForm.repo = ''
  createForm.branch = 'master'
  createForm.registerHook = true
  createForm.visibility = 'public'
  createForm.autoDeploy = meta.info.features?.deployAutoDefault !== false
  createOpen.value = true
  if (createForm.credentialId) loadRepos()
}

async function loadRepos() {
  const credId = createForm.credentialId
  reposReqSeq++
  const mySeq = reposReqSeq
  selectedRepoFullName.value = ''
  repos.value = []
  reposError.value = ''
  reposTruncated.value = false
  reposWarnings.value = []
  repoQuery.value = ''
  resetBranches()
  if (!credId) {
    reposLoading.value = false
    reposLoadedFor.value = ''
    return
  }
  reposLoading.value = true
  reposLoadedFor.value = credId
  try {
    const res = await listCredentialRepos(props.scope, credId)
    if (mySeq !== reposReqSeq || createForm.credentialId !== credId) return
    repos.value = res.items || []
    reposTruncated.value = !!res.truncated
    reposWarnings.value = Array.isArray(res.warnings) ? res.warnings : []
    const match = repos.value.find(
      (r) => r.owner === createForm.owner.trim() && r.repo === createForm.repo.trim(),
    )
    if (match) {
      selectedRepoFullName.value = match.fullName
      if (!createForm.branch.trim()) createForm.branch = match.defaultBranch || 'master'
      if (!branches.value.length && !branchesLoading.value) loadBranches()
    }
  } catch (e) {
    if (mySeq !== reposReqSeq || createForm.credentialId !== credId) return
    reposError.value = errorMessage(e)
    repos.value = []
    reposTruncated.value = false
    reposWarnings.value = []
  } finally {
    if (mySeq === reposReqSeq) reposLoading.value = false
  }
}

async function loadBranches() {
  const credId = createForm.credentialId
  const owner = createForm.owner.trim()
  const repoName = createForm.repo.trim()
  branchesReqSeq++
  const mySeq = branchesReqSeq
  branches.value = []
  branchesError.value = ''
  branchesLoadedFor.value = ''
  branchesTruncated.value = false
  if (!credId || !owner || !repoName) {
    branchesLoading.value = false
    return
  }
  const key = `${credId}|${owner}/${repoName}`
  branchesLoading.value = true
  try {
    const res = await listCredentialBranches(props.scope, credId, owner, repoName)
    if (mySeq !== branchesReqSeq) return
    branches.value = res.items || []
    branchesTruncated.value = !!res.truncated
    const current = createForm.branch
    if (!current || !branches.value.some((b) => b.name === current)) {
      const def = branches.value.find((b) => b.default)?.name
      if (def) createForm.branch = def
      else if (!current) createForm.branch = branches.value[0]?.name || 'master'
    }
  } catch (e) {
    if (mySeq !== branchesReqSeq) return
    branchesError.value = errorMessage(e)
    branches.value = []
    branchesTruncated.value = false
  } finally {
    if (mySeq === branchesReqSeq) {
      branchesLoading.value = false
      branchesLoadedFor.value = key
    }
  }
}

function resetFormForCredential() {
  resetRepoDiscovery()
  createForm.owner = ''
  createForm.repo = ''
  createForm.branch = 'master'
}

function onCredentialChange() {
  resetFormForCredential()
  const cred = credentials.value.find((c) => c.id === createForm.credentialId)
  if (cred && /^file:/i.test(cred.baseUrl || '')) {
    // 本地路径镜像无法通过平台 API 列出仓库，自动切换为手动输入。
    createForm.source = 'manual'
    return
  }
  if (createForm.source === 'platform' && createForm.credentialId) loadRepos()
}

function onSourceChange() {
  if (createForm.source === 'manual') {
    selectedRepoFullName.value = ''
    return
  }
  if (!createForm.credentialId) return
  if (reposLoadedFor.value !== createForm.credentialId) {
    loadRepos()
    return
  }
  const match = repos.value.find((r) => r.owner === createForm.owner.trim() && r.repo === createForm.repo.trim())
  if (match) {
    selectedRepoFullName.value = match.fullName
    if (!createForm.branch.trim()) createForm.branch = match.defaultBranch || 'master'
    if (!branches.value.length && !branchesLoading.value) loadBranches()
  } else {
    selectedRepoFullName.value = ''
  }
}

function onRepoSelect(value: string | undefined) {
  repoQuery.value = ''
  const repo = value ? repos.value.find((r) => r.fullName === value) : undefined
  if (!repo) {
    createForm.owner = ''
    createForm.repo = ''
    createForm.branch = 'master'
    resetBranches()
    return
  }
  createForm.owner = repo.owner
  createForm.repo = repo.repo
  createForm.branch = repo.defaultBranch || 'master'
  loadBranches()
}

function showSecret(binding: Binding) {
  if (binding.webhookSecret) {
    secretValue.value = binding.webhookSecret
    secretHookUrl.value = binding.hookUrl
    secretOpen.value = true
  }
}

async function submitCreate() {
  if (!createForm.credentialId || !createForm.owner.trim() || !createForm.repo.trim() || !createForm.branch.trim()) {
    ElMessage.warning(
      createForm.source === 'platform'
        ? '请选择凭据、仓库与分支（或手动填写完整的 owner、repo 与分支）'
        : '请填写完整的凭据、owner、repo 与分支',
    )
    return
  }
  saving.value = true
  try {
    const res = await createBinding(props.scope, {
      credentialId: createForm.credentialId,
      owner: createForm.owner.trim(),
      repo: createForm.repo.trim(),
      branch: createForm.branch.trim(),
      registerHook: createForm.registerHook,
      visibility: createForm.visibility,
      autoDeploy: createForm.autoDeploy,
    })
    createOpen.value = false
    if (res.webhookSecret) {
      showSecret(res)
      ElMessage.success('仓库绑定已创建，Hook 已注册')
    } else {
      ElMessage.success('仓库绑定已创建')
    }
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
    await load()
  } finally {
    saving.value = false
  }
}

function openProjectPage(row: Binding) {
  window.open(publicProjectPath(row.owner, row.repo, row.branchKey), '_blank', 'noopener,noreferrer')
}

function openEdit(row: Binding) {
  editId.value = row.id
  editForm.credentialId = row.credentialId
  editForm.branch = row.branch
  editForm.enabled = row.enabled
  editForm.autoDeploy = row.autoDeploy !== false
  editForm.visibility = row.visibility || 'public'
  editOpen.value = true
}

async function submitEdit() {
  saving.value = true
  try {
    await updateBinding(props.scope, editId.value, {
      credentialId: editForm.credentialId,
      branch: editForm.branch.trim(),
      enabled: editForm.enabled,
      autoDeploy: editForm.autoDeploy,
      visibility: editForm.visibility,
    })
    editOpen.value = false
    ElMessage.success('仓库绑定已更新')
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    saving.value = false
  }
}

async function onRegisterHook(row: Binding) {
  busyId.value = row.id
  try {
    const res = await registerHook(props.scope, row.id)
    showSecret(res)
    ElMessage.success(row.webhookId ? 'Hook 已更新' : 'Hook 已注册')
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    busyId.value = ''
  }
}

async function onDeleteHook(row: Binding) {
  try {
    await ElMessageBox.confirm(`确认删除 ${row.owner}/${row.repo} 在平台上的 Webhook？`, '删除 Hook', { type: 'warning', confirmButtonText: '删除' })
  } catch {
    return
  }
  busyId.value = row.id
  try {
    await deleteHook(props.scope, row.id)
    ElMessage.success('平台 Hook 已删除')
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    busyId.value = ''
  }
}

async function onDeploy(row: Binding) {
  try {
    const res = await deployBinding(props.scope, row.id)
    ElMessage.success(`已创建手动部署任务 ${res.task.id.slice(-8)}，可在部署任务页面查看进度`)
  } catch (e) {
    ElMessage.error(errorMessage(e))
  }
}

async function onViewConfig(row: Binding) {
  configOpen.value = true
  configLoading.value = true
  configRaw.value = ''
  configSource.value = ''
  try {
    const res = await getBindingConfig(props.scope, row.id)
    configSource.value = res.source
    if (res.raw) {
      try {
        configRaw.value = JSON.stringify(JSON.parse(res.raw), null, 2)
      } catch {
        configRaw.value = res.raw
      }
    } else {
      configRaw.value = ''
    }
  } catch (e) {
    ElMessage.error(errorMessage(e))
    configOpen.value = false
  } finally {
    configLoading.value = false
  }
}

function openUnlink(row: Binding) {
  unlinkTarget.value = row
  unlinkDeleteHook.value = !!row.webhookId
  unlinkOpen.value = true
}

async function submitUnlink() {
  if (!unlinkTarget.value) return
  saving.value = true
  try {
    await deleteBinding(props.scope, unlinkTarget.value.id, unlinkDeleteHook.value)
    unlinkOpen.value = false
    ElMessage.success('仓库绑定已解绑')
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    saving.value = false
  }
}

function openVisibility(row: Binding) {
  visibilityTarget.value = row
  visibilityOpen.value = true
}

async function searchTransferUsers(q: string) {
  const keyword = (q || '').trim()
  if (!keyword) return
  transferSearching.value = true
  try {
    const res = await searchUsers(keyword)
    transferOptions.value = res.items
  } catch {
    transferOptions.value = []
  } finally {
    transferSearching.value = false
  }
}

function openTransfer(row: Binding) {
  transferTarget.value = row
  transferUsername.value = ''
  transferOptions.value = row.ownerUsername ? [{ id: row.ownerUserId, username: row.ownerUsername, displayName: '' }] : []
  transferOpen.value = true
}

async function submitTransfer() {
  if (!transferTarget.value || !transferUsername.value.trim()) return
  saving.value = true
  try {
    await adminTransferBinding(transferTarget.value.id, { username: transferUsername.value.trim() })
    transferOpen.value = false
    ElMessage.success('仓库归属已转移')
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    saving.value = false
  }
}

onMounted(() => {
  meta.load().catch(() => undefined)
  load()
})
watch(() => props.scope, load)

watch(
  () => [createForm.owner, createForm.repo],
  () => {
    if (createForm.source !== 'platform') return
    const match = repos.value.find((r) => r.owner === createForm.owner.trim() && r.repo === createForm.repo.trim())
    selectedRepoFullName.value = match ? match.fullName : ''
  },
)
</script>

<style scoped>
.config-pre {
  background: var(--code-bg);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  padding: 12px;
  font-family: var(--font-mono);
  font-size: 12.5px;
  line-height: 1.55;
  overflow: auto;
  max-height: 420px;
  margin: 0;
}
.source-hint {
  margin-top: 4px;
  line-height: 1.5;
}
.repo-error {
  margin-top: 6px;
  margin-bottom: 0;
  width: 100%;
}
.repo-warning {
  margin-top: 6px;
  margin-bottom: 0;
  width: 100%;
  font-size: 12.5px;
}
.repo-warning-line {
  display: block;
}
.repo-option {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  width: 100%;
  max-width: 100%;
  overflow: hidden;
  line-height: 1.4;
}
.repo-option-name {
  flex: 0 1 auto;
  max-width: 62%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.repo-option-badge {
  flex: none;
}
.repo-option-desc {
  flex: 1 1 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  min-width: 0;
}
.branch-option-default {
  margin-left: 6px;
}
.badge-muted {
  background: var(--surface-muted);
  color: var(--text-muted);
}
.branch-cell,
.cell-ellipsis {
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>

<style>
/* The select-v2 popper is teleported to body, so these rules must be global. */
.repo-select-popper {
  width: auto;
  max-width: min(560px, 92vw);
}
.repo-select-popper .el-select-dropdown__list {
  max-width: 100%;
  box-sizing: border-box;
}
.repo-select-popper .el-select-dropdown__item {
  overflow: hidden;
}
</style>
