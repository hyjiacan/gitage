<template>
  <div>
    <AdminToolbar>
      <template #filters>
        <el-input v-model="keyword" clearable placeholder="搜索名称 / 地址 / 用户名" style="max-width: 220px" />
        <el-select v-model="platformFilter" clearable placeholder="平台" style="width: 130px">
          <el-option label="Gitea" value="gitea" />
          <el-option label="Gogs" value="gogs" />
          <el-option label="GitLab" value="gitlab" />
          <el-option label="GitHub" value="github" />
        </el-select>
        <el-select v-model="statusFilter" clearable placeholder="状态" style="width: 120px">
          <el-option label="启用" value="enabled" />
          <el-option label="已禁用" value="disabled" />
        </el-select>
        <el-button v-if="hasFilters" link type="primary" @click="clearFilters">清除筛选</el-button>
        <span class="faint">共 {{ filteredItems.length }} 条</span>
      </template>
      <template #actions>
        <el-button v-if="canMutate" type="primary" @click="openCreate">新增凭据</el-button>
      </template>
    </AdminToolbar>

    <div v-if="blockedReason" class="warning-alert" role="status">
      <span>{{ blockedReason }}</span>
    </div>
    <div v-if="auditorScopeNote" class="warning-alert" role="status">
      <span>{{ auditorScopeNote }}</span>
    </div>

    <div v-if="error" class="error-alert" role="alert">
      <span>加载失败：{{ error }}<template v-if="items.length > 0">（当前显示的是上次加载的数据）</template></span>
      <el-button size="small" @click="load()">重试</el-button>
    </div>

    <LoadingState v-if="loading && items.length === 0" text="正在加载凭据…" :rows="5" />
    <EmptyState
      v-else-if="!error && filteredItems.length === 0"
      :title="items.length === 0 ? '还没有凭据' : '没有匹配的凭据'"
      :description="items.length === 0 ? (canMutate ? '添加一个 Git 平台凭据后，就可以绑定仓库并自动注册 Webhook。' : blockedReason || '当前账号没有可用的凭据。') : '当前筛选条件下没有凭据，可清除筛选条件。'"
    >
      <el-button v-if="hasFilters && items.length > 0" @click="clearFilters">清除筛选</el-button>
      <el-button v-else-if="canMutate" type="primary" @click="openCreate">新增凭据</el-button>
    </EmptyState>
    <div v-else-if="filteredItems.length > 0" class="table-wrap">
      <el-table :data="pagedItems" style="width: 100%">
        <el-table-column prop="name" label="名称" min-width="130" show-overflow-tooltip />
        <el-table-column prop="platform" label="平台" width="90" />
        <el-table-column prop="baseUrl" label="平台地址" min-width="190" show-overflow-tooltip />
        <el-table-column label="认证方式" width="110">
          <template #default="{ row }">{{ row.authType === 'basic' ? 'Basic 账密' : 'Token' }}</template>
        </el-table-column>
        <el-table-column prop="username" label="用户名" width="120" show-overflow-tooltip>
          <template #default="{ row }">{{ row.username || '—' }}</template>
        </el-table-column>
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <span v-if="row.enabled !== false" class="badge badge-success">启用</span>
            <span v-else class="badge badge-muted">已禁用</span>
          </template>
        </el-table-column>
        <el-table-column prop="secretMasked" label="密钥" width="130">
          <template #default="{ row }"><span class="mono-text">{{ row.secretMasked }}</span></template>
        </el-table-column>
        <el-table-column v-if="scope === 'admin'" label="归属" width="120" show-overflow-tooltip>
          <template #default="{ row }">{{ row.ownerUsername || '系统' }}</template>
        </el-table-column>
        <el-table-column label="操作" width="110" fixed="right">
          <template #default="{ row }">
            <el-dropdown trigger="click" @command="(cmd: string) => onRowCommand(cmd, row)">
              <el-button size="small" :loading="testingId === row.id" :aria-label="`凭据 ${row.name} 的更多操作`">更多 ▾</el-button>
              <template #dropdown>
                <el-dropdown-menu>
                  <el-dropdown-item command="test" :disabled="!canMutate || testingId === row.id">测试连接</el-dropdown-item>
                  <el-dropdown-item v-if="canMutate" command="edit" :disabled="row.enabled === false">编辑</el-dropdown-item>
                  <el-dropdown-item v-if="scope === 'admin' && auth.canWriteAdmin" command="toggle">
                    {{ row.enabled === false ? '启用凭据' : '禁用凭据' }}
                  </el-dropdown-item>
                  <el-dropdown-item v-if="canMutate" command="delete" divided>删除凭据</el-dropdown-item>
                </el-dropdown-menu>
              </template>
            </el-dropdown>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <div v-if="!error && filteredItems.length > pageSize" class="pager">
      <el-pagination v-model:current-page="page" :page-size="pageSize" :total="filteredItems.length" layout="prev, pager, next, total" background />
    </div>

    <el-dialog v-model="dialogOpen" :title="editingId ? '编辑凭据' : '新增凭据'" width="min(520px, 94vw)">
      <el-form label-position="top" @submit.prevent>
        <el-form-item label="平台" required>
          <el-select v-model="form.platform" style="width: 100%">
            <el-option label="Gitea" value="gitea" />
            <el-option label="Gogs" value="gogs" />
            <el-option label="GitLab" value="gitlab" />
            <el-option label="GitHub" value="github" />
          </el-select>
        </el-form-item>
        <el-form-item label="平台地址" required>
          <el-input v-model="form.baseUrl" placeholder="例如 https://git.example.com" />
          <div class="faint">GitHub 需填写 API 基础地址（如 https://api.github.com 或企业地址 https://host/api/v3）；GitLab 填实例根地址。</div>
        </el-form-item>
        <el-form-item label="名称" required>
          <el-input v-model="form.name" maxlength="64" placeholder="便于识别的名称，如 gitea-prod" />
        </el-form-item>
        <el-form-item label="认证方式" required>
          <el-radio-group v-model="form.authType">
            <el-radio value="token">Token（推荐）</el-radio>
            <el-radio value="basic">Basic 账密（老平台）</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item :label="form.authType === 'basic' ? '用户名' : '用户名（可选）'" :required="form.authType === 'basic'">
          <el-input v-model="form.username" autocomplete="off" placeholder="平台登录用户名" />
        </el-form-item>
        <el-form-item :label="form.authType === 'basic' ? '密码' : '个人访问 Token'" :required="!editingId">
          <el-input v-model="form.secret" type="password" show-password autocomplete="new-password" :placeholder="editingId ? '留空表示不修改现有密钥' : '请输入 Token 或密码'" />
          <div class="faint">密钥仅用于平台 API 调用与 Git 克隆认证，不会以明文返回。</div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogOpen = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="save">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import type { Credential } from '@/types'
import type { Scope } from '@/api'
import { adminToggleCredential, createCredential, deleteCredential, listCredentials, testCredential, updateCredential } from '@/api'
import { errorMessage } from '@/api/client'
import AdminToolbar from '@/components/AdminToolbar.vue'
import EmptyState from '@/components/EmptyState.vue'
import LoadingState from '@/components/LoadingState.vue'
import { useAuthStore } from '@/stores/auth'
import { useMetaStore } from '@/stores/meta'

const props = defineProps<{ scope: Scope }>()
const auth = useAuthStore()
const meta = useMetaStore()

const blockedReason = computed(() => {
  if (auth.isAuditor) return '只读审计员仅可查看，不能创建、修改或测试凭据。'
  if (props.scope === 'admin') return ''
  if (!meta.userFeaturesEnabled && !auth.isAdmin) return '管理员已关闭平台功能，非管理员暂不可创建凭据、仓库绑定或手动部署。'
  if (auth.user && auth.user.role === 'user' && !auth.user.trusted) return '当前账号未获得平台功能权限（可信用户），请联系管理员授权。'
  return ''
})
const auditorScopeNote = computed(() => {
  if (!(props.scope === 'admin' && auth.isAuditor)) return ''
  return '只读审计员当前仅能查看本人名下的凭据，无法查看其他用户的凭据；全量只读查看范围待管理员确认。'
})

const canMutate = computed(() => !blockedReason.value)

const items = ref<Credential[]>([])
const loading = ref(true)
const error = ref('')
const testingId = ref('')

const keyword = ref('')
const platformFilter = ref('')
const statusFilter = ref('')
const page = ref(1)
const pageSize = 10
const hasFilters = computed(() => !!keyword.value.trim() || !!platformFilter.value || !!statusFilter.value)

const filteredItems = computed(() => {
  const q = keyword.value.trim().toLowerCase()
  return items.value.filter((row) => {
    if (platformFilter.value && row.platform !== platformFilter.value) return false
    if (statusFilter.value === 'enabled' && row.enabled === false) return false
    if (statusFilter.value === 'disabled' && row.enabled !== false) return false
    if (q) {
      const hay = [row.name, row.baseUrl, row.username].join(' ').toLowerCase()
      if (!hay.includes(q)) return false
    }
    return true
  })
})

const pagedItems = computed(() => {
  const start = (page.value - 1) * pageSize
  return filteredItems.value.slice(start, start + pageSize)
})

watch([keyword, platformFilter, statusFilter], () => {
  page.value = 1
})

watch(
  () => filteredItems.value.length,
  (len) => {
    const maxPage = Math.max(1, Math.ceil(len / pageSize))
    if (page.value > maxPage) page.value = maxPage
  },
)

function clearFilters() {
  keyword.value = ''
  platformFilter.value = ''
  statusFilter.value = ''
  page.value = 1
}

const dialogOpen = ref(false)
const editingId = ref('')
const saving = ref(false)
const form = reactive({
  platform: 'gitea',
  baseUrl: '',
  authType: 'token',
  username: '',
  name: '',
  secret: '',
})

async function load() {
  if (items.value.length === 0) loading.value = true
  error.value = ''
  try {
    const res = await listCredentials(props.scope)
    items.value = res.items
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

function resetForm() {
  form.platform = 'gitea'
  form.baseUrl = ''
  form.authType = 'token'
  form.username = ''
  form.name = ''
  form.secret = ''
}

function openCreate() {
  editingId.value = ''
  resetForm()
  dialogOpen.value = true
}

function openEdit(row: Credential) {
  editingId.value = row.id
  form.platform = row.platform
  form.baseUrl = row.baseUrl
  form.authType = row.authType
  form.username = row.username
  form.name = row.name
  form.secret = ''
  dialogOpen.value = true
}

function onRowCommand(cmd: string, row: Credential) {
  if (cmd === 'test') test(row)
  else if (cmd === 'edit') openEdit(row)
  else if (cmd === 'toggle') toggleEnabled(row)
  else if (cmd === 'delete') remove(row)
}

async function save() {
  if (!form.baseUrl.trim() || !form.name.trim()) {
    ElMessage.warning('请填写平台地址与名称')
    return
  }
  if (!editingId.value && !form.secret) {
    ElMessage.warning('请填写 Token 或密码')
    return
  }
  if (form.authType === 'basic' && !form.username.trim()) {
    ElMessage.warning('Basic 认证需要填写用户名')
    return
  }
  saving.value = true
  try {
    const payload = {
      platform: form.platform,
      baseUrl: form.baseUrl.trim(),
      authType: form.authType,
      username: form.username.trim(),
      name: form.name.trim(),
      secret: form.secret,
    }
    if (editingId.value) {
      await updateCredential(props.scope, editingId.value, payload)
      ElMessage.success('凭据已更新')
    } else {
      await createCredential(props.scope, payload)
      ElMessage.success('凭据已创建')
    }
    dialogOpen.value = false
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    saving.value = false
  }
}

async function test(row: Credential) {
  testingId.value = row.id
  try {
    const res = await testCredential(props.scope, row.id)
    if (res.ok) {
      ElMessage.success(res.username ? `连接成功（账号 ${res.username}）` : '连接成功')
    } else {
      ElMessage.error(`连接失败：${res.message}`)
    }
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    testingId.value = ''
  }
}

async function toggleEnabled(row: Credential) {
  const next = row.enabled === false
  try {
    await ElMessageBox.confirm(
      next ? `确认启用凭据「${row.name}」？启用后其下仓库绑定可恢复部署。` : `确认禁用凭据「${row.name}」？禁用后其下仓库绑定不可部署、Webhook 将被忽略。`,
      next ? '启用凭据' : '禁用凭据',
      { type: 'warning' },
    )
  } catch {
    return
  }
  try {
    await adminToggleCredential(row.id, next)
    ElMessage.success(next ? '凭据已启用' : '凭据已禁用')
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  }
}

async function remove(row: Credential) {
  try {
    await ElMessageBox.confirm(`确认删除凭据「${row.name}」？仍被仓库绑定时无法删除。`, '删除凭据', { type: 'warning', confirmButtonText: '删除' })
  } catch {
    return
  }
  try {
    await deleteCredential(props.scope, row.id)
    ElMessage.success('凭据已删除')
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  }
}

onMounted(() => {
  meta.load().catch(() => undefined)
  load()
})
watch(
  () => props.scope,
  () => {
    clearFilters()
    load()
  },
)
</script>
