<template>
  <div class="login-page">
    <div class="login-theme-toggle"><ThemeToggle /></div>
    <div class="login-card">
      <div class="login-brand">{{ siteName }}</div>
      <div class="login-sub">首次初始化管理员</div>

      <div class="info-banner">
        <span>这是系统的首次启动初始化页面。创建第一个管理员账号后，本页面与初始化接口会永久关闭。</span>
      </div>

      <div v-if="checkError" class="error-alert" role="alert">
        <span>无法检查初始化状态：{{ checkError }}</span>
        <el-button size="small" :loading="checking" @click="checkStatus">重试</el-button>
      </div>
      <div v-else-if="checking" class="loading-block">正在检查初始化状态…</div>
      <template v-else>
        <div v-if="errorMsg" class="error-alert" role="alert">
          <span>{{ errorMsg }}</span>
        </div>
        <form @submit.prevent="submit">
          <el-form label-position="top" @submit.prevent>
            <el-form-item label="用户名" required>
              <el-input v-model="username" autocomplete="username" placeholder="请输入用户名" autofocus />
            </el-form-item>
            <el-form-item label="密码" required>
              <el-input v-model="password" type="password" show-password autocomplete="new-password" placeholder="请输入密码" />
              <div class="faint field-hint">密码要求：{{ policyHint }}</div>
              <div v-if="passwordError" class="field-error" role="alert">{{ passwordError }}</div>
            </el-form-item>
            <el-form-item label="确认密码" required>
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
            <el-form-item :label="auth.setupTokenRequired ? '初始化令牌（必填）' : '初始化令牌（可选）'" :required="auth.setupTokenRequired">
              <el-input
                v-model="setupToken"
                type="password"
                show-password
                autocomplete="off"
                :placeholder="auth.setupTokenRequired ? '已配置初始化令牌，请填写 security.setup_token' : '当前未配置初始化令牌，可留空'"
              />
              <div class="faint field-hint">
                {{ auth.setupTokenRequired ? '当前站点配置了初始化令牌（security.setup_token），创建管理员时必须填写该令牌。' : '当前未配置初始化令牌，可直接在初始化页面创建管理员。' }}
              </div>
            </el-form-item>
            <el-button type="primary" native-type="submit" :loading="submitting" @click="submit">
              {{ submitting ? '初始化中…' : '创建管理员并进入后台' }}
            </el-button>
          </el-form>
        </form>
      </template>

      <p class="faint login-back"><a href="/">← 返回站点首页</a></p>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { useAuthStore, hasSessionHint } from '@/stores/auth'
import { getSetupStatus } from '@/api'
import { ApiClientError, errorMessage } from '@/api/client'
import { defaultPasswordPolicy, passwordPolicyHint, validatePassword } from '@/utils/password'
import ThemeToggle from '@/components/ThemeToggle.vue'

const auth = useAuthStore()
const router = useRouter()

const checking = ref(true)
const submitting = ref(false)
const errorMsg = ref('')
const checkError = ref('')
const siteName = ref('Gitage')

const username = ref('')
const password = ref('')
const confirmPassword = ref('')
const displayName = ref('')
const email = ref('')
const setupToken = ref('')

const policy = computed(() => auth.passwordPolicy || defaultPasswordPolicy)
const policyHint = computed(() => passwordPolicyHint(policy.value))
const passwordError = computed(() => (password.value ? validatePassword(password.value, policy.value) : ''))

async function redirectAway() {
  if (!auth.loaded && hasSessionHint()) await auth.fetchMe()
  router.replace(auth.user ? '/manage/profile' : '/manage/login')
}

async function checkStatus() {
  checking.value = true
  checkError.value = ''
  try {
    const st = await getSetupStatus()
    auth.initialized = st.initialized
    auth.setupRequired = st.setupRequired
    auth.registrationEnabled = st.registrationEnabled
    auth.setupTokenRequired = !!st.setupTokenRequired
    if (st.siteName) siteName.value = st.siteName
    if (st.passwordPolicy) auth.passwordPolicy = { ...defaultPasswordPolicy, ...st.passwordPolicy }
    auth.providersLoaded = true
    auth.providersError = ''
  } catch (e) {
    checkError.value = errorMessage(e)
    checking.value = false
    return
  } finally {
    checking.value = false
  }
  if (!auth.setupRequired) {
    await redirectAway()
  }
}

async function submit() {
  if (submitting.value) return
  errorMsg.value = ''
  if (auth.setupRequired === false) {
    await redirectAway()
    return
  }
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
  if (auth.setupTokenRequired && !setupToken.value.trim()) {
    errorMsg.value = '请填写初始化令牌'
    return
  }
  submitting.value = true
  try {
    await auth.setup({
      username: name,
      password: password.value,
      displayName: displayName.value.trim(),
      email: email.value.trim(),
      setupToken: setupToken.value.trim(),
    })
    ElMessage.success('初始化完成，已自动登录')
    router.replace('/manage/profile')
  } catch (e) {
    const msg = errorMessage(e)
    errorMsg.value = msg
    ElMessage.error(msg)
    if (e instanceof ApiClientError && e.status === 403) {
      await auth.fetchProviders(true)
      await redirectAway()
    }
  } finally {
    submitting.value = false
  }
}

onMounted(checkStatus)
</script>

<style scoped>
.login-back {
  margin: 18px 0 0;
  text-align: center;
}
.field-hint {
  margin-top: 2px;
  line-height: 1.4;
}
</style>
