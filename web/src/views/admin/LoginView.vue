<template>
  <div class="login-page">
    <div class="login-theme-toggle"><ThemeToggle /></div>
    <div class="login-card">
      <div class="login-brand">{{ meta.siteName }}</div>
      <div class="login-sub">{{ pageMode === 'register' ? '注册新账号' : '登录管理后台' }}</div>

      <div v-if="auth.providersError" class="error-alert" role="alert">
        <span>登录配置加载失败：{{ auth.providersError }}</span>
        <el-button size="small" :loading="providersRetrying" @click="retryProviders">重试</el-button>
      </div>
      <div v-if="auth.providersLoaded && auth.setupRequired" class="info-banner">
        <span>系统尚未初始化管理员，正在转到初始化页面…</span>
        <router-link to="/manage/setup">前往初始化</router-link>
      </div>
      <div v-else-if="auth.providersLoaded && !auth.initialized" class="error-alert" role="status">
        <span>系统尚未初始化管理员，且自动初始化入口已锁定。请先在服务器运行 <code>gitage init-admin</code> 创建管理员账号。</span>
      </div>
      <div v-if="providerErrors.length > 0" class="warning-alert" role="status">
        <span v-for="(msg, idx) in providerErrors" :key="idx">{{ msg }}</span>
      </div>

      <div v-if="canRegister" class="auth-tabs" role="tablist" aria-label="登录或注册">
        <button
          ref="loginTabEl"
          id="login-tab"
          type="button"
          role="tab"
          class="auth-tab"
          :class="{ active: pageMode === 'login' }"
          :aria-selected="pageMode === 'login'"
          aria-controls="auth-panel"
          :tabindex="pageMode === 'login' ? 0 : -1"
          @click="setPageMode('login')"
          @keydown="onTabKeydown"
        >
          登录
        </button>
        <button
          ref="registerTabEl"
          id="register-tab"
          type="button"
          role="tab"
          class="auth-tab"
          :class="{ active: pageMode === 'register' }"
          :aria-selected="pageMode === 'register'"
          aria-controls="auth-panel"
          :tabindex="pageMode === 'register' ? 0 : -1"
          @click="setPageMode('register')"
          @keydown="onTabKeydown"
        >
          注册
        </button>
      </div>

      <form
        id="auth-panel"
        :role="canRegister ? 'tabpanel' : undefined"
        :aria-labelledby="canRegister ? (pageMode === 'login' ? 'login-tab' : 'register-tab') : undefined"
        @submit.prevent="submit"
      >
        <div v-if="errorMsg" class="error-alert" role="alert">
          <span>{{ errorMsg }}</span>
        </div>
        <el-form label-position="top" @submit.prevent>
          <el-form-item :label="mode === 'ldap' ? 'LDAP 用户名' : '用户名'">
            <el-input v-model="username" autocomplete="username" placeholder="请输入用户名" autofocus />
          </el-form-item>
          <template v-if="pageMode === 'register'">
            <el-form-item label="密码">
              <el-input v-model="password" type="password" show-password autocomplete="new-password" placeholder="请输入密码" />
              <div class="faint field-hint">密码要求：{{ policyHint }}</div>
              <div v-if="registerPwdError" class="field-error" role="alert">{{ registerPwdError }}</div>
            </el-form-item>
            <el-form-item label="确认密码">
              <el-input
                v-model="confirmPassword"
                type="password"
                show-password
                autocomplete="new-password"
                placeholder="请再次输入密码"
                @keyup.enter="submit"
              />
            </el-form-item>
            <el-form-item label="显示名称（可选）">
              <el-input v-model="displayName" autocomplete="name" placeholder="请输入显示名称（可选）" />
            </el-form-item>
            <el-form-item label="邮箱（可选）">
              <el-input v-model="email" type="email" autocomplete="email" placeholder="请输入邮箱（可选）" />
            </el-form-item>
          </template>
          <el-form-item v-else label="密码">
            <el-input v-model="password" type="password" show-password autocomplete="current-password" placeholder="请输入密码" @keyup.enter="submit" />
          </el-form-item>
          <el-button type="primary" native-type="submit" :loading="submitting" @click="submit">
            {{ submitLabel }}
          </el-button>
        </el-form>
      </form>

      <template v-if="pageMode === 'login' && (externalProviders.length > 0 || ldapProvider)">
        <div class="login-divider">其他登录方式</div>
        <div class="provider-list">
          <button v-if="ldapProvider" type="button" class="provider-btn" @click="toggleMode">
            {{ mode === 'ldap' ? '使用本地账号登录' : '使用 LDAP 账号登录' }}
          </button>
          <a v-for="p in externalProviders" :key="p.name" class="provider-btn" :href="p.loginUrl || `/api/v1/auth/login/${p.name}`">
            使用 {{ p.name.toUpperCase() }} 登录
          </a>
        </div>
      </template>

      <p class="faint login-back"><a href="/">← 返回站点首页</a></p>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { useAuthStore } from '@/stores/auth'
import { useMetaStore } from '@/stores/meta'
import { errorMessage } from '@/api/client'
import { passwordPolicyHint, validatePassword } from '@/utils/password'
import ThemeToggle from '@/components/ThemeToggle.vue'

const auth = useAuthStore()
const meta = useMetaStore()
const route = useRoute()
const router = useRouter()

const pageMode = ref<'login' | 'register'>('login')
const username = ref('')
const password = ref('')
const confirmPassword = ref('')
const displayName = ref('')
const email = ref('')
const submitting = ref(false)
const providersRetrying = ref(false)
const errorMsg = ref('')
const mode = ref<'local' | 'ldap'>('local')
const loginTabEl = ref<HTMLButtonElement | null>(null)
const registerTabEl = ref<HTMLButtonElement | null>(null)

const policy = computed(() => auth.passwordPolicy || meta.passwordPolicy)
const policyHint = computed(() => passwordPolicyHint(policy.value))
const registerPwdError = computed(() => {
  if (pageMode.value !== 'register' || !password.value) return ''
  return validatePassword(password.value, policy.value)
})

const ldapProvider = computed(() => auth.providers.find((p) => p.name === 'ldap' && p.enabled))
const externalProviders = computed(() => auth.providers.filter((p) => p.enabled && (p.name === 'oidc' || p.name === 'oauth2')))
const providerErrors = computed<string[]>(() => {
  if (auth.providerStatuses.length > 0) {
    return auth.providerStatuses
      .filter((s) => s.configuredEnabled && !s.ready && s.state === 'error')
      .map((s) => `${s.name.toUpperCase()} 外部登录暂不可用：${s.error || '初始化失败，请检查系统配置'}`)
  }
  return auth.providers
    .filter((p) => p.name !== 'local' && p.error)
    .map((p) => `${p.name.toUpperCase()} 外部登录暂不可用：${p.error}`)
})
const canRegister = computed(() => auth.registrationEnabled && auth.initialized && !auth.setupRequired)
const submitLabel = computed(() => {
  if (pageMode.value === 'register') return submitting.value ? '注册中…' : '注册'
  return submitting.value ? '登录中…' : '登录'
})

function setPageMode(next: 'login' | 'register') {
  if (pageMode.value === next) return
  pageMode.value = next
  errorMsg.value = ''
  password.value = ''
  confirmPassword.value = ''
  if (next === 'register') mode.value = 'local'
}

function toggleMode() {
  mode.value = mode.value === 'ldap' ? 'local' : 'ldap'
  errorMsg.value = ''
}

function onTabKeydown(e: KeyboardEvent) {
  if (!canRegister.value) return
  let next: 'login' | 'register' | null = null
  if (e.key === 'ArrowRight' || e.key === 'ArrowDown' || e.key === 'End') next = 'register'
  else if (e.key === 'ArrowLeft' || e.key === 'ArrowUp' || e.key === 'Home') next = 'login'
  if (!next) return
  e.preventDefault()
  setPageMode(next)
  nextTick(() => (next === 'login' ? loginTabEl.value : registerTabEl.value)?.focus())
}

async function retryProviders() {
  providersRetrying.value = true
  try {
    await auth.fetchProviders(true)
    if (auth.setupRequired) router.replace('/manage/setup')
  } finally {
    providersRetrying.value = false
  }
}

function redirectAfterLogin() {
  const redirect = typeof route.query.redirect === 'string' && route.query.redirect.startsWith('/manage') ? route.query.redirect : '/manage/profile'
  router.replace(redirect)
}

async function submitLogin() {
  if (!username.value.trim() || !password.value) {
    errorMsg.value = '请输入用户名和密码'
    return
  }
  if (mode.value === 'ldap') {
    await auth.loginWithLdap(username.value.trim(), password.value)
  } else {
    await auth.login(username.value.trim(), password.value)
  }
  redirectAfterLogin()
}

async function submitRegister() {
  const name = username.value.trim()
  if (!name || !password.value) {
    errorMsg.value = '请输入用户名和密码'
    return
  }
  const pwdErr = validatePassword(password.value, policy.value)
  if (pwdErr) {
    errorMsg.value = pwdErr
    return
  }
  if (password.value !== confirmPassword.value) {
    errorMsg.value = '两次输入的密码不一致'
    return
  }
  const res = await auth.register({
    username: name,
    password: password.value,
    displayName: displayName.value.trim(),
    email: email.value.trim(),
  })
  if (res.pendingApproval) {
    ElMessage.success('注册成功，账号正在等待管理员审批，审批通过后方可登录')
    pageMode.value = 'login'
    password.value = ''
    confirmPassword.value = ''
    return
  }
  ElMessage.success('注册成功，已自动登录')
  router.replace('/manage/profile')
}

async function submit() {
  if (submitting.value) return
  errorMsg.value = ''
  if (auth.setupRequired) {
    router.replace('/manage/setup')
    return
  }
  submitting.value = true
  try {
    if (pageMode.value === 'register') {
      await submitRegister()
    } else {
      await submitLogin()
    }
  } catch (e) {
    errorMsg.value = errorMessage(e)
  } finally {
    submitting.value = false
  }
}

watch(
  () => auth.setupRequired,
  (required) => {
    if (required) router.replace('/manage/setup')
  },
)

watch(canRegister, (allowed) => {
  if (!allowed && pageMode.value === 'register') setPageMode('login')
})

onMounted(async () => {
  const oauthError = typeof route.query.error === 'string' ? route.query.error.trim() : ''
  if (oauthError) errorMsg.value = oauthError
  await Promise.all([auth.fetchProviders(), meta.load().catch(() => undefined)])
  if (auth.setupRequired && auth.providersLoaded) {
    router.replace('/manage/setup')
  }
})
</script>

<style scoped>
.login-back {
  margin: 18px 0 0;
  text-align: center;
}
.auth-tabs {
  display: flex;
  border: 1px solid var(--border-strong);
  border-radius: var(--radius-md);
  overflow: hidden;
  margin-bottom: 16px;
}
.auth-tab {
  flex: 1;
  appearance: none;
  border: none;
  background: var(--surface);
  color: var(--text-muted);
  font: inherit;
  font-size: 13px;
  padding: 7px 10px;
  cursor: pointer;
}
.auth-tab + .auth-tab {
  border-left: 1px solid var(--border);
}
.auth-tab:hover:not(.active) {
  background: var(--surface-muted);
  color: var(--text);
}
.auth-tab.active {
  background: var(--primary-soft);
  color: var(--primary);
  font-weight: 600;
}
.field-hint {
  margin-top: 2px;
  line-height: 1.4;
}
</style>
