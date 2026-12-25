<template>
  <header class="app-header">
    <div class="header-inner">
      <router-link class="brand" to="/" :title="siteName" :aria-label="`${siteName} 首页`">{{ siteName }}</router-link>
      <button
        class="menu-toggle"
        type="button"
        :aria-expanded="menuOpen"
        aria-controls="primary-nav"
        :aria-label="menuOpen ? '关闭导航菜单' : '打开导航菜单'"
        @click="menuOpen = !menuOpen"
      >
        <span class="menu-bar"></span>
        <span class="menu-bar"></span>
        <span class="menu-bar"></span>
      </button>
      <nav id="primary-nav" class="primary-nav" :class="{ open: menuOpen }" aria-label="主导航">
        <router-link to="/" exact-active-class="active" @click="menuOpen = false">首页</router-link>
        <router-link to="/projects/" active-class="active" @click="menuOpen = false">项目</router-link>
        <router-link to="/about" active-class="active" @click="menuOpen = false">关于</router-link>
        <div class="nav-extra">
          <template v-if="auth.user">
            <div class="nav-user" :title="userTitle" :aria-label="`当前登录用户：${displayName}`">
              <span class="nav-user-label">当前用户</span>
              <span class="nav-user-name">{{ displayName }}</span>
            </div>
            <a class="nav-manage-link" href="/manage/profile" @click="menuOpen = false">管理后台</a>
            <button type="button" class="nav-logout-btn" @click="logout">退出登录</button>
          </template>
          <a v-else class="nav-manage-link" href="/manage/login" @click="menuOpen = false">登录 / 注册</a>
          <OnboardingGuide scope="public" button-class="nav-guide-btn" trigger-text="使用引导" />
          <ThemeToggle labeled />
        </div>
      </nav>
      <div class="header-right">
        <ThemeToggle />
        <OnboardingGuide scope="public" button-class="header-guide-btn" trigger-text="使用引导" />
        <el-dropdown v-if="auth.user" trigger="click" placement="bottom-end" @command="onUserCommand">
          <button type="button" class="header-user-btn" :title="userTitle" :aria-label="`当前登录用户：${displayName}，打开账号菜单`">
            <span class="header-user">{{ displayName }}</span>
            <span class="header-user-caret" aria-hidden="true">▾</span>
          </button>
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item command="manage">管理后台</el-dropdown-item>
              <el-dropdown-item command="logout" divided>退出登录</el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
        <a v-else class="manage-link" href="/manage/login">登录 / 注册</a>
      </div>
    </div>
  </header>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useMetaStore } from '@/stores/meta'
import { useAuthStore } from '@/stores/auth'
import OnboardingGuide from '@/components/OnboardingGuide.vue'
import ThemeToggle from '@/components/ThemeToggle.vue'

const menuOpen = ref(false)
const meta = useMetaStore()
const auth = useAuthStore()
const siteName = computed(() => meta.info.name || 'Gitage')
const displayName = computed(() => auth.user?.displayName || auth.user?.username || '')
const userTitle = computed(() => {
  if (!auth.user) return ''
  const name = displayName.value
  const account = auth.user.username && auth.user.username !== name ? `（${auth.user.username}）` : ''
  return `当前登录用户：${name}${account}`
})

function onUserCommand(command: string) {
  if (command === 'manage') {
    window.location.href = '/manage/profile'
  } else if (command === 'logout') {
    void logout()
  }
}

async function logout() {
  await auth.logout()
  menuOpen.value = false
}
</script>

<style scoped>
.app-header {
  position: sticky;
  top: 0;
  z-index: var(--z-header, 30);
  background: var(--surface);
  border-bottom: 1px solid var(--border);
}
.header-inner {
  width: 100%;
  height: 52px;
  padding: 0 24px;
  display: flex;
  align-items: center;
  gap: 24px;
  min-width: 0;
}
.brand {
  font-family: var(--font-mono);
  font-weight: 700;
  font-size: 17px;
  letter-spacing: -0.02em;
  color: var(--text);
  text-decoration: none;
  max-width: 260px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  min-width: 0;
}
.brand:hover {
  text-decoration: none;
  color: var(--primary);
}
.primary-nav {
  display: flex;
  align-items: center;
  gap: 4px;
  flex: 1;
  min-width: 0;
}
.primary-nav a {
  color: var(--text-muted);
  padding: 6px 10px;
  border-radius: var(--radius-sm);
  font-size: 14px;
  text-decoration: none;
  border-bottom: 2px solid transparent;
  white-space: nowrap;
}
.primary-nav a:hover {
  color: var(--text);
  background: var(--surface-muted);
}
.primary-nav a.active {
  color: var(--primary);
  border-bottom-color: var(--primary);
  font-weight: 500;
}
.nav-extra {
  display: none;
}
.header-right {
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: 8px;
  flex: none;
}
.manage-link {
  display: inline-flex;
  align-items: center;
  height: 30px;
  padding: 0 12px;
  border: 1px solid var(--border-strong);
  border-radius: var(--radius-md);
  color: var(--text);
  font-size: 13px;
  text-decoration: none;
  white-space: nowrap;
}
.manage-link:hover {
  border-color: var(--primary);
  color: var(--primary);
  text-decoration: none;
}
.header-user-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 30px;
  padding: 0 10px;
  border: 1px solid var(--border-strong);
  border-radius: var(--radius-md);
  background: transparent;
  color: var(--text);
  font: inherit;
  font-size: 13px;
  cursor: pointer;
  white-space: nowrap;
}
.header-user-btn:hover {
  border-color: var(--primary);
  color: var(--primary);
}
.header-user {
  max-width: 150px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 13px;
  font-weight: 600;
  color: inherit;
}
.header-user-caret {
  flex: none;
  color: var(--text-faint);
  font-size: 11px;
  line-height: 1;
}
.nav-logout-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  height: 30px;
  padding: 0 12px;
  border: 1px solid var(--border-strong);
  border-radius: var(--radius-md);
  background: transparent;
  color: var(--text-muted);
  font: inherit;
  font-size: 13px;
  cursor: pointer;
  white-space: nowrap;
}
.nav-logout-btn:hover {
  border-color: var(--danger);
  color: var(--danger);
}
.nav-user {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  padding: 8px 2px 4px;
  font-size: 13px;
  color: var(--text);
}
.nav-user-label {
  flex: none;
  color: var(--text-faint);
  font-size: 12px;
}
.nav-user-name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-weight: 600;
}
.header-right :deep(.onboarding-trigger) {
  height: 30px;
  font-size: 13px;
}
.menu-toggle {
  display: none;
  background: transparent;
  border: 1px solid var(--border-strong);
  border-radius: var(--radius-md);
  width: 36px;
  height: 36px;
  padding: 8px;
  cursor: pointer;
  flex-direction: column;
  justify-content: space-between;
  margin-left: auto;
}
.menu-bar {
  display: block;
  height: 2px;
  background: var(--text);
}
@media (max-width: 767px) {
  .header-inner {
    padding: 0 16px;
    gap: 10px;
  }
  .brand {
    max-width: 40vw;
  }
  .menu-toggle {
    display: flex;
  }
  .primary-nav {
    display: none;
    position: absolute;
    top: 52px;
    left: 0;
    right: 0;
    background: var(--surface);
    border-bottom: 1px solid var(--border);
    flex-direction: column;
    align-items: stretch;
    padding: 8px 16px 12px;
    gap: 2px;
  }
  .primary-nav.open {
    display: flex;
  }
  .primary-nav a {
    padding: 10px 6px;
    border-bottom: 1px solid var(--border);
    border-radius: 0;
    min-height: 44px;
    display: flex;
    align-items: center;
  }
  .nav-extra {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding-top: 8px;
  }
  .primary-nav .nav-manage-link {
    border: 1px solid var(--border-strong);
    border-radius: var(--radius-md);
    padding: 10px 12px;
    color: var(--text);
  }
  .nav-logout-btn {
    min-height: 44px;
    font-size: 14px;
  }
  .header-right {
    display: none;
  }
  .nav-extra :deep(.onboarding-trigger) {
    min-height: 44px;
    justify-content: center;
  }
}
</style>
