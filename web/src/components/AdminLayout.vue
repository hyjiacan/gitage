<template>
  <div class="admin-shell">
    <a class="skip-link" href="#admin-content">跳到主要内容</a>
    <aside class="admin-side" :class="{ open: sideOpen }" aria-label="管理导航">
      <div class="side-brand">
        <a href="/" class="brand-name">Gitage</a>
        <span class="faint">管理后台</span>
      </div>
      <nav class="side-nav">
        <div class="nav-group-title">{{ auth.isAuditor ? '账号' : '我的管理' }}</div>
        <router-link to="/manage/profile" active-class="active" @click="sideOpen = false">个人资料</router-link>
        <template v-if="!auth.isAuditor">
          <router-link to="/manage/credentials" active-class="active" @click="sideOpen = false">我的凭据</router-link>
          <router-link to="/manage/repositories" active-class="active" @click="sideOpen = false">我的仓库</router-link>
          <router-link to="/manage/deploys" active-class="active" @click="sideOpen = false">我的部署任务</router-link>
        </template>

        <template v-if="auth.isStaff">
          <div class="nav-group-title">系统管理{{ auth.isAuditor ? '（只读）' : '' }}</div>
          <router-link to="/manage/system/users" active-class="active" @click="sideOpen = false">用户管理</router-link>
          <router-link to="/manage/system/credentials" active-class="active" @click="sideOpen = false">全部凭据</router-link>
          <router-link to="/manage/system/repositories" active-class="active" @click="sideOpen = false">全部仓库绑定</router-link>
          <router-link to="/manage/system/deploys" active-class="active" @click="sideOpen = false">全部部署任务</router-link>
          <router-link to="/manage/system/settings" active-class="active" @click="sideOpen = false">系统设置</router-link>
          <router-link to="/manage/system/status" active-class="active" @click="sideOpen = false">系统状态</router-link>
          <router-link to="/manage/system/audit-logs" active-class="active" @click="sideOpen = false">审计日志</router-link>
        </template>
      </nav>
      <div class="side-user">
        <div class="user-name" :title="auth.user?.displayName || auth.user?.username">{{ auth.user?.displayName || auth.user?.username }}</div>
        <div class="faint side-role" :title="`${auth.user?.username} · ${roleLabel}`">{{ auth.user?.username }} · {{ roleLabel }}</div>
        <div v-if="auth.user && !auth.isAdmin && auth.user.role === 'user'" class="side-trust" :class="{ trusted: auth.user.trusted }">
          {{ auth.user.trusted ? '可信用户 · 已授权平台功能' : '未授权平台功能（仅可信用户可用）' }}
        </div>
        <div v-if="auth.user && auth.user.pendingApproval" class="side-trust">待管理员审批</div>
      </div>
    </aside>
    <div v-if="sideOpen" class="side-backdrop" @click="sideOpen = false"></div>

    <div class="admin-main">
      <header class="admin-topbar">
        <button type="button" class="side-toggle" :aria-expanded="sideOpen" aria-label="打开导航" @click="sideOpen = !sideOpen">
          <span class="bar"></span><span class="bar"></span><span class="bar"></span>
        </button>
        <span class="topbar-title" :title="title">{{ title }}</span>
        <span v-if="auth.isAuditor" class="badge badge-7d topbar-badge">只读审计员</span>
        <span class="spacer"></span>
        <OnboardingGuide
          scope="admin"
          :user-id="auth.user?.id"
          :role="auth.user?.role"
          button-class="topbar-guide-btn"
          trigger-text="使用引导"
        />
        <a href="/" class="topbar-link">返回站点</a>
        <el-button size="small" @click="logout">退出登录</el-button>
      </header>
      <main id="admin-content" class="admin-content" tabindex="-1">
        <router-view />
      </main>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { useMetaStore } from '@/stores/meta'
import OnboardingGuide from '@/components/OnboardingGuide.vue'

const auth = useAuthStore()
const meta = useMetaStore()
const route = useRoute()
const router = useRouter()
const sideOpen = ref(false)

const title = computed(() => (typeof route.meta.title === 'string' ? route.meta.title : '管理'))
const roleLabel = computed(() => {
  const role = auth.user?.role
  if (role === 'admin') return '管理员'
  if (role === 'auditor') return '只读审计员'
  return '普通用户'
})

onMounted(() => {
  meta.load().catch(() => undefined)
})

async function logout() {
  await auth.logout()
  router.replace('/manage/login')
}
</script>

<style scoped>
.admin-shell {
  min-height: 100vh;
  display: flex;
  background: var(--bg);
}
.admin-side {
  width: 220px;
  flex: none;
  background: var(--surface);
  border-right: 1px solid var(--border);
  display: flex;
  flex-direction: column;
  position: sticky;
  top: 0;
  height: 100vh;
  z-index: 40;
}
.side-brand {
  padding: 14px 16px 12px;
  border-bottom: 1px solid var(--border);
  display: flex;
  flex-direction: column;
  gap: 1px;
}
.brand-name {
  font-family: var(--font-mono);
  font-weight: 700;
  font-size: 16px;
  color: var(--text);
  text-decoration: none;
}
.brand-name:hover {
  color: var(--primary);
  text-decoration: none;
}
.side-nav {
  flex: 1;
  overflow-y: auto;
  padding: 10px 8px;
  display: flex;
  flex-direction: column;
  gap: 1px;
}
.nav-group-title {
  font-size: 11.5px;
  font-weight: 600;
  color: var(--text-faint);
  letter-spacing: 0.04em;
  padding: 12px 8px 4px;
}
.nav-group-title:first-child {
  padding-top: 2px;
}
.side-nav a {
  display: block;
  padding: 6px 10px;
  border-radius: var(--radius-sm);
  color: var(--text-muted);
  font-size: 13.5px;
  text-decoration: none;
  border-left: 2px solid transparent;
}
.side-nav a:hover {
  background: var(--surface-muted);
  color: var(--text);
}
.side-nav a.active {
  background: var(--primary-soft);
  color: var(--primary);
  font-weight: 500;
  border-left-color: var(--primary);
}
.side-user {
  padding: 12px 16px;
  border-top: 1px solid var(--border);
  font-size: 12.5px;
}
.user-name {
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 13.5px;
}
.admin-main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
}
.admin-topbar {
  height: 52px;
  background: var(--surface);
  border-bottom: 1px solid var(--border);
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 0 20px;
  position: sticky;
  top: 0;
  z-index: 30;
}
.topbar-title {
  font-weight: 600;
  font-size: 14.5px;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.topbar-badge {
  flex: none;
}
.topbar-guide-btn {
  height: 26px;
  font-size: 12.5px;
  padding: 0 9px;
  flex: none;
}
.side-role {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.side-trust {
  margin-top: 4px;
  font-size: 11.5px;
  color: var(--update-24h);
  line-height: 1.4;
  overflow-wrap: anywhere;
}
.side-trust.trusted {
  color: var(--success);
}
.topbar-link {
  font-size: 13px;
}
.spacer {
  flex: 1;
}
.side-toggle {
  display: none;
  width: 34px;
  height: 34px;
  border: 1px solid var(--border-strong);
  background: var(--surface);
  border-radius: var(--radius-md);
  padding: 8px;
  flex-direction: column;
  justify-content: space-between;
  cursor: pointer;
}
.side-toggle .bar {
  display: block;
  height: 2px;
  background: var(--text);
}
.admin-content {
  flex: 1;
  min-width: 0;
  padding: 20px;
  max-width: 1400px;
  width: 100%;
}
.admin-content:focus {
  outline: none;
}
.side-backdrop {
  display: none;
}

@media (max-width: 899px) {
  .admin-side {
    position: fixed;
    left: 0;
    top: 0;
    bottom: 0;
    transform: translateX(-100%);
    transition: transform 0.18s ease;
    box-shadow: 0 8px 24px rgba(24, 24, 27, 0.18);
  }
  .admin-side.open {
    transform: translateX(0);
  }
  .side-backdrop {
    display: block;
    position: fixed;
    inset: 0;
    background: rgba(24, 24, 27, 0.35);
    z-index: 35;
  }
  .side-toggle {
    display: flex;
  }
  .admin-topbar {
    padding: 0 12px;
  }
  .admin-content {
    padding: 14px;
  }
}
</style>
