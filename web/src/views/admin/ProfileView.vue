<template>
  <div>
    <div v-if="auth.user?.external" class="warning-alert external-hint" role="status">
      <span>
        当前通过外部身份{{ auth.user.provider ? `（${auth.user.provider}）` : '' }}登录，未创建本地账号；资料与密码由身份提供方管理，无法在本地修改。
      </span>
    </div>
    <div v-if="!auth.user?.external" class="admin-section">
      <h2>基本信息</h2>
      <el-form :label-position="formLabelPosition" :label-width="isNarrow ? 'auto' : '110px'" style="max-width: 480px" @submit.prevent>
        <el-form-item label="用户名">
          <el-input :model-value="auth.user?.username" disabled />
        </el-form-item>
        <el-form-item label="角色">
          <el-input :model-value="roleLabel" disabled />
        </el-form-item>
        <el-form-item label="显示名称">
          <el-input v-model="profileForm.displayName" maxlength="100" placeholder="显示名称" />
        </el-form-item>
        <el-form-item label="邮箱">
          <el-input v-model="profileForm.email" maxlength="200" placeholder="name@example.com" />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :loading="savingProfile" @click="saveProfile">保存资料</el-button>
        </el-form-item>
      </el-form>
    </div>

    <div v-if="!auth.user?.external" class="admin-section">
      <h2>修改密码</h2>
      <el-form :label-position="formLabelPosition" :label-width="isNarrow ? 'auto' : '110px'" style="max-width: 480px" @submit.prevent>
        <el-form-item label="当前密码">
          <el-input v-model="pwdForm.currentPassword" type="password" show-password autocomplete="current-password" />
        </el-form-item>
        <el-form-item label="新密码">
          <el-input v-model="pwdForm.newPassword" type="password" show-password autocomplete="new-password" :placeholder="`密码要求：${policyHint}`" />
          <div class="faint field-hint">密码要求：{{ policyHint }}</div>
          <div v-if="newPasswordError" class="field-error" role="alert">{{ newPasswordError }}</div>
        </el-form-item>
        <el-form-item label="确认新密码">
          <el-input v-model="pwdForm.confirmPassword" type="password" show-password autocomplete="new-password" />
        </el-form-item>
        <el-form-item>
          <el-button :loading="savingPwd" @click="savePassword">修改密码</el-button>
          <span class="faint pwd-note">修改后其他会话将被注销</span>
        </el-form-item>
      </el-form>
    </div>

    <div v-if="!auth.user?.external" class="admin-section">
      <h2>外部身份绑定</h2>
      <p v-if="!auth.user?.identities || auth.user.identities.length === 0" class="hint">当前没有绑定任何外部身份（OIDC / OAuth2 / LDAP）。</p>
      <div v-else class="table-wrap">
        <el-table :data="auth.user.identities" style="width: 100%">
          <el-table-column prop="provider" label="提供方" width="110" />
          <el-table-column prop="subject" label="Subject" min-width="220" show-overflow-tooltip />
          <el-table-column prop="email" label="邮箱" min-width="180" show-overflow-tooltip />
          <el-table-column prop="displayName" label="显示名称" min-width="140" />
          <el-table-column label="操作" width="110">
            <template #default="{ row }">
              <el-button size="small" type="danger" link @click="removeIdentity(row.id)">解绑</el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>
    </div>

    <div class="admin-section">
      <div class="section-head-row">
        <h2>我的会话</h2>
        <el-button size="small" @click="loadSessions">刷新</el-button>
      </div>
      <div v-if="sessionsLoading" class="loading-block">加载会话中…</div>
      <div v-else-if="sessions.length === 0" class="hint">没有活动会话。</div>
      <div v-else class="table-wrap">
        <el-table :data="sessions" style="width: 100%">
          <el-table-column label="状态" width="100">
            <template #default="{ row }">
              <span v-if="row.current" class="badge badge-primary">当前会话</span>
              <span v-else class="faint">—</span>
            </template>
          </el-table-column>
          <el-table-column label="登录时间" width="170">
            <template #default="{ row }">{{ absoluteTime(row.createdAt) }}</template>
          </el-table-column>
          <el-table-column label="过期时间" width="170">
            <template #default="{ row }">{{ absoluteTime(row.expiresAt) }}</template>
          </el-table-column>
          <el-table-column prop="ip" label="IP" width="140" />
          <el-table-column prop="userAgent" label="User-Agent" min-width="220" show-overflow-tooltip />
          <el-table-column label="操作" width="100">
            <template #default="{ row }">
              <el-button size="small" type="danger" link @click="revokeSession(row)">注销</el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { useAuthStore } from '@/stores/auth'
import { useMetaStore } from '@/stores/meta'
import { errorMessage } from '@/api/client'
import { changePassword, deleteIdentity, deleteSession, listSessions, updateProfile, type SessionItem } from '@/api'
import { absoluteTime } from '@/utils/time'
import { useNarrowScreen } from '@/utils/responsive'
import { passwordPolicyHint, validatePassword } from '@/utils/password'

const auth = useAuthStore()
const meta = useMetaStore()
const router = useRouter()
const isNarrow = useNarrowScreen()
const formLabelPosition = computed<'top' | 'right'>(() => (isNarrow.value ? 'top' : 'right'))
const policyHint = computed(() => passwordPolicyHint(meta.passwordPolicy))
const newPasswordError = computed(() => (pwdForm.newPassword ? validatePassword(pwdForm.newPassword, meta.passwordPolicy) : ''))
const roleLabel = computed(() => {
  const role = auth.user?.role
  if (role === 'admin') return '管理员'
  if (role === 'auditor') return '只读审计员'
  return auth.user?.trusted ? '普通用户（可信用户）' : '普通用户（未授权平台功能）'
})

const profileForm = reactive({ displayName: '', email: '' })
const savingProfile = ref(false)
const pwdForm = reactive({ currentPassword: '', newPassword: '', confirmPassword: '' })
const savingPwd = ref(false)

const sessions = ref<SessionItem[]>([])
const sessionsLoading = ref(false)

watch(
  () => auth.user,
  (u) => {
    if (u) {
      profileForm.displayName = u.displayName || ''
      profileForm.email = u.email || ''
    }
  },
  { immediate: true },
)

async function saveProfile() {
  savingProfile.value = true
  try {
    await updateProfile({ displayName: profileForm.displayName, email: profileForm.email })
    await auth.fetchMe(true)
    ElMessage.success('资料已保存')
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    savingProfile.value = false
  }
}

async function savePassword() {
  if (!pwdForm.newPassword) {
    ElMessage.warning('请输入新密码')
    return
  }
  const pwdErr = validatePassword(pwdForm.newPassword, meta.passwordPolicy)
  if (pwdErr) {
    ElMessage.warning(pwdErr)
    return
  }
  if (pwdForm.newPassword !== pwdForm.confirmPassword) {
    ElMessage.warning('两次输入的新密码不一致')
    return
  }
  savingPwd.value = true
  try {
    await changePassword(pwdForm.currentPassword, pwdForm.newPassword)
    ElMessage.success('密码已修改，其他会话已注销')
    pwdForm.currentPassword = ''
    pwdForm.newPassword = ''
    pwdForm.confirmPassword = ''
    loadSessions()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    savingPwd.value = false
  }
}

async function removeIdentity(id: string) {
  try {
    await ElMessageBox.confirm('解绑后该外部账号将无法直接登录此本地账号，确认解绑？', '解绑外部身份', { type: 'warning' })
  } catch {
    return
  }
  try {
    await deleteIdentity(id)
    await auth.fetchMe(true)
    ElMessage.success('已解绑')
  } catch (e) {
    ElMessage.error(errorMessage(e))
  }
}

async function loadSessions() {
  sessionsLoading.value = true
  try {
    const res = await listSessions()
    sessions.value = res.items
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    sessionsLoading.value = false
  }
}

async function revokeSession(row: SessionItem) {
  try {
    await ElMessageBox.confirm(
      row.current ? '确认注销当前会话？注销后将立即退出登录并返回登录页。' : '确认注销该会话？该设备需要重新登录。',
      row.current ? '注销当前会话' : '注销会话',
      { type: 'warning', confirmButtonText: row.current ? '注销并退出登录' : '注销', cancelButtonText: '取消' },
    )
  } catch {
    return
  }
  try {
    await deleteSession(row.id)
    ElMessage.success(row.current ? '当前会话已注销，正在退出登录' : '会话已注销')
    if (row.current) {
      await auth.logout()
      router.replace('/manage/login')
      return
    }
    await loadSessions()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  }
}

onMounted(() => {
  meta.load().catch(() => undefined)
  loadSessions()
})
</script>

<style scoped>
.section-head-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 12px;
}
.section-head-row h2 {
  margin: 0;
}
.pwd-note {
  margin-left: 8px;
}
.external-hint {
  margin-bottom: 16px;
}
</style>
