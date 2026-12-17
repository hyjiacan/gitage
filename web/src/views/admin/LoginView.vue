<template>
  <div class="login-page">
    <div class="login-card">
      <div class="login-brand">Gitage</div>
      <div class="login-sub">登录管理后台</div>

      <div v-if="!auth.initialized" class="error-alert">
        <span>系统尚未初始化管理员，请先在服务器运行 <code>gitage init-admin</code>。</span>
      </div>

      <form @submit.prevent="submit">
        <div v-if="errorMsg" class="error-alert" role="alert">
          <span>{{ errorMsg }}</span>
        </div>
        <el-form label-position="top" @submit.prevent>
          <el-form-item :label="mode === 'ldap' ? 'LDAP 用户名' : '用户名'">
            <el-input v-model="username" autocomplete="username" placeholder="请输入用户名" autofocus />
          </el-form-item>
          <el-form-item label="密码">
            <el-input v-model="password" type="password" show-password autocomplete="current-password" placeholder="请输入密码" @keyup.enter="submit" />
          </el-form-item>
          <el-button type="primary" native-type="submit" :loading="submitting" @click="submit">
            {{ submitting ? '登录中…' : '登录' }}
          </el-button>
        </el-form>
      </form>

      <template v-if="externalProviders.length > 0 || ldapProvider">
        <div class="login-divider">其他登录方式</div>
        <div class="provider-list">
          <button
            v-if="ldapProvider"
            type="button"
            class="provider-btn"
            @click="toggleMode"
          >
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
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { errorMessage } from '@/api/client'

const auth = useAuthStore()
const route = useRoute()
const router = useRouter()

const username = ref('')
const password = ref('')
const submitting = ref(false)
const errorMsg = ref('')
const mode = ref<'local' | 'ldap'>('local')

const ldapProvider = computed(() => auth.providers.find((p) => p.name === 'ldap' && p.enabled))
const externalProviders = computed(() => auth.providers.filter((p) => p.enabled && (p.name === 'oidc' || p.name === 'oauth2')))

function toggleMode() {
  mode.value = mode.value === 'ldap' ? 'local' : 'ldap'
  errorMsg.value = ''
}

async function submit() {
  if (submitting.value) return
  errorMsg.value = ''
  if (!username.value.trim() || !password.value) {
    errorMsg.value = '请输入用户名和密码'
    return
  }
  submitting.value = true
  try {
    if (mode.value === 'ldap') {
      await auth.loginWithLdap(username.value.trim(), password.value)
    } else {
      await auth.login(username.value.trim(), password.value)
    }
    const redirect = typeof route.query.redirect === 'string' && route.query.redirect.startsWith('/manage') ? route.query.redirect : '/manage/profile'
    router.replace(redirect)
  } catch (e) {
    errorMsg.value = errorMessage(e)
  } finally {
    submitting.value = false
  }
}

onMounted(() => {
  auth.fetchProviders()
})
</script>

<style scoped>
.login-back {
  margin: 18px 0 0;
  text-align: center;
}
</style>
