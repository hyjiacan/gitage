<template>
  <div>
    <div class="admin-view-head">
      <div>
        <h1 class="page-title">用户管理</h1>
        <p class="page-subtitle">创建、编辑、禁用、分配角色、重置密码与查看外部身份绑定。至少保留一个可用管理员。</p>
      </div>
      <el-button type="primary" @click="openCreate">新增用户</el-button>
    </div>

    <div class="inline-form">
      <el-input v-model="q" clearable placeholder="搜索用户名 / 显示名 / 邮箱" style="max-width: 280px" @keyup.enter="reloadFirst" @clear="reloadFirst" />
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
        <el-table-column prop="username" label="用户名" min-width="130" />
        <el-table-column prop="displayName" label="显示名称" min-width="130" />
        <el-table-column prop="email" label="邮箱" min-width="180">
          <template #default="{ row }">{{ row.email || '—' }}</template>
        </el-table-column>
        <el-table-column label="角色" width="100">
          <template #default="{ row }">
            <span class="badge" :class="row.role === 'admin' ? 'badge-24h' : 'badge-7d'">{{ row.role === 'admin' ? '管理员' : '普通用户' }}</span>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <span v-if="row.enabled" class="badge badge-7d">启用</span>
            <span v-else class="badge" style="background: var(--surface-muted); color: var(--text-muted)">已禁用</span>
          </template>
        </el-table-column>
        <el-table-column label="外部身份" min-width="130">
          <template #default="{ row }">
            <template v-if="row.identities && row.identities.length">
              <span v-for="ident in row.identities" :key="ident.id" class="badge badge-7d" style="margin-right: 4px">{{ ident.provider }}</span>
            </template>
            <span v-else class="faint">—</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="300" fixed="right">
          <template #default="{ row }">
            <div class="actions-row">
              <el-button size="small" @click="openEdit(row)">编辑</el-button>
              <el-button size="small" @click="openReset(row)">重置密码</el-button>
              <el-button size="small" @click="toggle(row)">{{ row.enabled ? '禁用' : '启用' }}</el-button>
              <el-button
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

    <el-dialog v-model="createOpen" title="新增用户" width="480px">
      <el-form label-position="top" @submit.prevent>
        <el-form-item label="用户名" required>
          <el-input v-model="createForm.username" autocomplete="off" placeholder="2-64 位字母数字及 . _ - @" />
        </el-form-item>
        <el-form-item label="初始密码" required>
          <el-input v-model="createForm.password" type="password" show-password autocomplete="new-password" placeholder="至少 8 位" />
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
          </el-radio-group>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="createOpen = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="submitCreate">创建</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="editOpen" title="编辑用户" width="480px">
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
          </el-radio-group>
        </el-form-item>
        <el-form-item>
          <el-checkbox v-model="editForm.enabled">启用账号</el-checkbox>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="editOpen = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="submitEdit">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="resetOpen" title="重置密码" width="420px">
      <p>为 <strong>{{ resetTarget?.username }}</strong> 设置新密码，重置后该用户的全部会话将被注销。</p>
      <el-input v-model="resetPassword" type="password" show-password autocomplete="new-password" placeholder="新密码，至少 8 位" />
      <template #footer>
        <el-button @click="resetOpen = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="submitReset">重置密码</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import type { User } from '@/types'
import { adminCreateUser, adminDeleteUser, adminListUsers, adminResetPassword, adminToggleUser, adminUpdateUser } from '@/api'
import { errorMessage } from '@/api/client'
import { useAuthStore } from '@/stores/auth'

const auth = useAuthStore()
const items = ref<User[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = 20
const q = ref('')
const loading = ref(true)
const error = ref('')
const saving = ref(false)

const createOpen = ref(false)
const createForm = reactive({ username: '', password: '', displayName: '', email: '', role: 'user' })
const editOpen = ref(false)
const editTarget = ref<User | null>(null)
const editForm = reactive({ displayName: '', email: '', role: 'user', enabled: true })
const resetOpen = ref(false)
const resetTarget = ref<User | null>(null)
const resetPassword = ref('')

async function load() {
  loading.value = true
  error.value = ''
  try {
    const res = await adminListUsers({ q: q.value.trim() || undefined, page: page.value, pageSize })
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
  if (resetPassword.value.length < 8) {
    ElMessage.warning('新密码至少 8 位')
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
    await ElMessageBox.confirm(row.enabled ? `确认禁用用户 ${row.username}？禁用后其会话将失效。` : `确认启用用户 ${row.username}？`, row.enabled ? '禁用用户' : '启用用户', { type: 'warning' })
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

onMounted(load)
</script>

<style scoped>
.pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 14px;
}
</style>
