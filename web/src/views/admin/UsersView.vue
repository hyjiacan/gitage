<template>
  <div>
    <div class="admin-view-head">
      <div>
        <h1 class="page-title">用户管理</h1>
        <p class="page-subtitle">创建、编辑、禁用、分配角色（管理员 / 普通用户 / 只读审计员）、开关可信用户授权、审批自助注册账号、重置密码与查看外部身份绑定。至少保留一个可用管理员。</p>
      </div>
      <el-button v-if="auth.canWriteAdmin" type="primary" @click="openCreate">新增用户</el-button>
    </div>

    <div class="inline-form">
      <el-input v-model="q" clearable placeholder="搜索用户名 / 显示名 / 邮箱" style="max-width: 260px" @keyup.enter="reloadFirst" @clear="reloadFirst" />
      <el-select v-model="statusFilter" clearable placeholder="全部状态" style="width: 160px" @change="reloadFirst">
        <el-option label="待审批" value="pending" />
        <el-option label="已启用" value="enabled" />
        <el-option label="已禁用" value="disabled" />
        <el-option label="可信用户" value="trusted" />
        <el-option label="不可信用户" value="untrusted" />
      </el-select>
      <el-button @click="reloadFirst">搜索</el-button>
      <span class="faint">共 {{ total }} 个用户</span>
    </div>

    <div v-if="error" class="error-alert">
      <span>{{ error }}</span>
      <el-button size="small" @click="load">重试</el-button>
    </div>

    <div v-if="loading" class="loading-block">正在加载用户…</div>
    <div v-else class="table-wrap">
      <el-table :data="items" style="width: 100%">
        <el-table-column prop="username" label="用户名" min-width="130" show-overflow-tooltip />
        <el-table-column prop="displayName" label="显示名称" min-width="130" show-overflow-tooltip />
        <el-table-column prop="email" label="邮箱" min-width="170" show-overflow-tooltip>
          <template #default="{ row }">{{ row.email || '—' }}</template>
        </el-table-column>
        <el-table-column label="角色" width="120">
          <template #default="{ row }">
            <span class="badge" :class="roleBadgeClass(row.role)">{{ roleLabel(row.role) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="可信用户" width="100">
          <template #default="{ row }">
            <span class="badge" :class="row.trusted ? 'badge-7d' : 'badge-muted'">{{ row.trusted ? '可信' : '不可信' }}</span>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="100">
          <template #default="{ row }">
            <span v-if="row.pendingApproval" class="badge badge-24h">待审批</span>
            <span v-else-if="row.enabled" class="badge badge-7d">启用</span>
            <span v-else class="badge badge-muted">已禁用</span>
          </template>
        </el-table-column>
        <el-table-column label="外部身份" min-width="110">
          <template #default="{ row }">
            <template v-if="row.identities && row.identities.length">
              <span v-for="ident in row.identities" :key="ident.id" class="badge badge-7d" style="margin-right: 4px">{{ ident.provider }}</span>
            </template>
            <span v-else class="faint">—</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="380" fixed="right">
          <template #default="{ row }">
            <div class="actions-row">
              <el-button v-if="row.pendingApproval && auth.canWriteAdmin" size="small" type="primary" @click="approve(row)">批准</el-button>
              <el-button v-if="auth.canWriteAdmin" size="small" @click="openEdit(row)">编辑</el-button>
              <el-button v-if="auth.canWriteAdmin" size="small" @click="openReset(row)">重置密码</el-button>
              <el-button v-if="auth.canWriteAdmin" size="small" @click="toggle(row)">{{ row.enabled ? '禁用' : '启用' }}</el-button>
              <el-button size="small" @click="openSessions(row)">会话</el-button>
              <el-button
                v-if="auth.canWriteAdmin"
                size="small"
                type="danger"
                link
                :disabled="row.id === auth.user?.id"
                :title="row.id === auth.user?.id ? '不能删除当前登录的账号' : '删除用户'"
                @click="remove(row)"
              >
                删除
              </el-button>
            </div>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <div class="pager">
      <el-pagination v-model:current-page="page" :page-size="pageSize" :total="total" layout="prev, pager, next, total" background @current-change="load" />
    </div>

    <el-dialog v-model="createOpen" title="新增用户" width="min(480px, 94vw)">
      <el-form label-position="top" @submit.prevent>
        <el-form-item label="用户名" required>
          <el-input v-model="createForm.username" autocomplete="off" placeholder="2-64 位字母数字及 . _ - @" />
        </el-form-item>
        <el-form-item label="初始密码" required>
          <el-input v-model="createForm.password" type="password" show-password autocomplete="new-password" placeholder="需满足系统密码策略（默认至少 8 位）" />
        </el-form-item>
        <el-form-item label="显示名称">
          <el-input v-model="createForm.displayName" />
        </el-form-item>
        <el-form-item label="邮箱">
          <el-input v-model="createForm.email" />
        </el-form-item>
        <el-form-item label="角色">
          <el-radio-group v-model="createForm.role">
            <el-radio value="user">普通用户</el-radio>
            <el-radio value="admin">管理员</el-radio>
            <el-radio value="auditor">只读审计员</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item>
          <el-checkbox v-model="createForm.trusted">可信用户（允许使用平台凭据、仓库绑定与手动部署）</el-checkbox>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="createOpen = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="submitCreate">创建</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="editOpen" title="编辑用户" width="min(480px, 94vw)">
      <el-form label-position="top" @submit.prevent>
        <el-form-item label="用户名">
          <el-input :model-value="editTarget?.username" disabled />
        </el-form-item>
        <el-form-item label="显示名称">
          <el-input v-model="editForm.displayName" />
        </el-form-item>
        <el-form-item label="邮箱">
          <el-input v-model="editForm.email" />
        </el-form-item>
        <el-form-item label="角色">
          <el-radio-group v-model="editForm.role">
            <el-radio value="user">普通用户</el-radio>
            <el-radio value="admin">管理员</el-radio>
            <el-radio value="auditor">只读审计员</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item>
          <el-checkbox v-model="editForm.enabled">启用账号</el-checkbox>
        </el-form-item>
        <el-form-item>
          <el-checkbox v-model="editForm.trusted">可信用户（独立于角色；允许使用平台功能）</el-checkbox>
          <div class="faint">关闭后该用户仍可浏览与使用个人资料，但不能创建凭据/绑定或手动部署。</div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="editOpen = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="submitEdit">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="resetOpen" title="重置密码" width="min(420px, 94vw)">
      <p>为 <strong>{{ resetTarget?.username }}</strong> 设置新密码，重置后该用户的全部会话将被注销。</p>
      <el-input v-model="resetPassword" type="password" show-password autocomplete="new-password" placeholder="新密码，需满足系统密码策略" />
      <template #footer>
        <el-button @click="resetOpen = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="submitReset">重置密码</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="sessionsOpen" :title="`在线会话 · ${sessionsTarget?.username || ''}`" width="min(760px, 96vw)">
      <div class="section-head-row">
        <span class="faint">共 {{ sessions.length }} 个有效会话</span>
        <div class="actions-row">
          <el-button size="small" :loading="sessionsLoading" @click="loadSessions">刷新</el-button>
          <el-button v-if="auth.canWriteAdmin" size="small" type="danger" :disabled="sessions.length === 0" @click="revokeAllSessions">全部强制下线</el-button>
        </div>
      </div>
      <div v-if="sessionsLoading" class="loading-block">正在加载会话…</div>
      <EmptyState v-else-if="sessions.length === 0" title="没有有效会话" description="该用户当前没有登录会话。" />
      <div v-else class="table-wrap">
        <el-table :data="sessions" style="width: 100%">
          <el-table-column label="创建时间" width="160">
            <template #default="{ row }">{{ absoluteTime(row.createdAt) }}</template>
          </el-table-column>
          <el-table-column label="过期时间" width="160">
            <template #default="{ row }">{{ absoluteTime(row.expiresAt) }}</template>
          </el-table-column>
          <el-table-column prop="ip" label="IP" width="120" show-overflow-tooltip />
          <el-table-column prop="userAgent" label="User-Agent" min-width="200" show-overflow-tooltip />
          <el-table-column v-if="auth.canWriteAdmin" label="操作" width="90">
            <template #default="{ row }">
              <el-button size="small" type="danger" link @click="revokeSession(row)">下线</el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import type { AdminSessionItem, User, UserRole } from '@/types'
import {
  adminApproveUser,
  adminCreateUser,
  adminDeleteUser,
  adminListUserSessions,
  adminListUsers,
  adminResetPassword,
  adminRevokeSession,
  adminRevokeUserSessions,
  adminToggleUser,
  adminUpdateUser,
} from '@/api'
import { errorMessage } from '@/api/client'
import { useAuthStore } from '@/stores/auth'
import { absoluteTime } from '@/utils/time'
import EmptyState from '@/components/EmptyState.vue'

const auth = useAuthStore()
const items = ref<User[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = 20
const q = ref('')
const statusFilter = ref('')
const loading = ref(true)
const error = ref('')
const saving = ref(false)

const createOpen = ref(false)
const createForm = reactive({ username: '', password: '', displayName: '', email: '', role: 'user' as UserRole, trusted: true })
const editOpen = ref(false)
const editTarget = ref<User | null>(null)
const editForm = reactive({ displayName: '', email: '', role: 'user' as UserRole, enabled: true, trusted: true })
const resetOpen = ref(false)
const resetTarget = ref<User | null>(null)
const resetPassword = ref('')

const sessionsOpen = ref(false)
const sessionsTarget = ref<User | null>(null)
const sessions = ref<AdminSessionItem[]>([])
const sessionsLoading = ref(false)

function roleLabel(role: string): string {
  if (role === 'admin') return '管理员'
  if (role === 'auditor') return '只读审计员'
  return '普通用户'
}

function roleBadgeClass(role: string): string {
  if (role === 'admin') return 'badge-24h'
  if (role === 'auditor') return 'badge-7d'
  return 'badge-muted'
}

watch(
  () => auth.isAdmin,
  (isAdmin) => {
    if (isAdmin && !auth.providersLoaded) return
  },
)

async function load() {
  loading.value = true
  error.value = ''
  try {
    const res = await adminListUsers({
      q: q.value.trim() || undefined,
      status: statusFilter.value || undefined,
      page: page.value,
      pageSize,
    })
    items.value = res.items
    total.value = res.total
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

function reloadFirst() {
  page.value = 1
  load()
}

function openCreate() {
  createForm.username = ''
  createForm.password = ''
  createForm.displayName = ''
  createForm.email = ''
  createForm.role = 'user'
  createForm.trusted = true
  createOpen.value = true
}

async function submitCreate() {
  if (!createForm.username.trim() || !createForm.password) {
    ElMessage.warning('请填写用户名与初始密码')
    return
  }
  saving.value = true
  try {
    await adminCreateUser({
      username: createForm.username.trim(),
      password: createForm.password,
      displayName: createForm.displayName.trim(),
      email: createForm.email.trim(),
      role: createForm.role,
      trusted: createForm.trusted,
    })
    createOpen.value = false
    ElMessage.success('用户已创建')
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    saving.value = false
  }
}

function openEdit(row: User) {
  editTarget.value = row
  editForm.displayName = row.displayName
  editForm.email = row.email
  editForm.role = row.role
  editForm.enabled = row.enabled
  editForm.trusted = !!row.trusted
  editOpen.value = true
}

async function submitEdit() {
  if (!editTarget.value) return
  saving.value = true
  try {
    await adminUpdateUser(editTarget.value.id, {
      displayName: editForm.displayName,
      email: editForm.email,
      role: editForm.role,
      enabled: editForm.enabled,
      trusted: editForm.trusted,
    })
    editOpen.value = false
    ElMessage.success('用户已更新')
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    saving.value = false
  }
}

function openReset(row: User) {
  resetTarget.value = row
  resetPassword.value = ''
  resetOpen.value = true
}

async function submitReset() {
  if (!resetTarget.value) return
  if (!resetPassword.value) {
    ElMessage.warning('请输入新密码')
    return
  }
  saving.value = true
  try {
    await adminResetPassword(resetTarget.value.id, resetPassword.value)
    resetOpen.value = false
    ElMessage.success('密码已重置，该用户会话已注销')
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    saving.value = false
  }
}

async function toggle(row: User) {
  try {
    await ElMessageBox.confirm(
      row.enabled ? `确认禁用用户 ${row.username}？禁用后其会话将失效。` : `确认启用用户 ${row.username}？`,
      row.enabled ? '禁用用户' : '启用用户',
      { type: 'warning' },
    )
  } catch {
    return
  }
  try {
    await adminToggleUser(row.id)
    ElMessage.success(row.enabled ? '用户已禁用' : '用户已启用')
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  }
}

async function approve(row: User) {
  try {
    await adminApproveUser(row.id)
    ElMessage.success(`已批准用户 ${row.username}`)
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  }
}

async function remove(row: User) {
  try {
    await ElMessageBox.confirm(`确认删除用户 ${row.username}？该操作不可恢复。`, '删除用户', { type: 'warning', confirmButtonText: '删除' })
  } catch {
    return
  }
  try {
    await adminDeleteUser(row.id)
    ElMessage.success('用户已删除')
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  }
}

async function loadSessions() {
  if (!sessionsTarget.value) return
  sessionsLoading.value = true
  try {
    const res = await adminListUserSessions(sessionsTarget.value.id)
    sessions.value = res.items
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    sessionsLoading.value = false
  }
}

function openSessions(row: User) {
  sessionsTarget.value = row
  sessions.value = []
  sessionsOpen.value = true
  loadSessions()
}

async function revokeSession(row: AdminSessionItem) {
  try {
    await ElMessageBox.confirm('确认强制下线该会话？用户需要重新登录。', '强制下线', { type: 'warning' })
  } catch {
    return
  }
  try {
    await adminRevokeSession(row.id)
    ElMessage.success('会话已下线')
    await loadSessions()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  }
}

async function revokeAllSessions() {
  if (!sessionsTarget.value) return
  try {
    await ElMessageBox.confirm(`确认强制下线用户 ${sessionsTarget.value.username} 的全部会话？`, '全部强制下线', { type: 'warning' })
  } catch {
    return
  }
  try {
    const res = await adminRevokeUserSessions(sessionsTarget.value.id)
    ElMessage.success(`已下线 ${res.revoked} 个会话`)
    await loadSessions()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  }
}

onMounted(load)
</script>

<style scoped>
.pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 14px;
  overflow-x: auto;
}
.section-head-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  margin-bottom: 10px;
}
.badge-muted {
  background: var(--surface-muted);
  color: var(--text-muted);
}
</style>
