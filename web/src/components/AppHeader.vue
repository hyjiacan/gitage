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
          <a v-if="auth.user" class="nav-manage-link" href="/manage/profile" @click="menuOpen = false">管理后台</a>
          <a v-else class="nav-manage-link" href="/manage/login" @click="menuOpen = false">登录 / 注册</a>
          <OnboardingGuide scope="public" button-class="nav-guide-btn" trigger-text="使用引导" />
          <ThemeToggle labeled />
        </div>
      </nav>
      <div class="header-right">
        <ThemeToggle />
        <OnboardingGuide scope="public" button-class="header-guide-btn" trigger-text="使用引导" />
        <a v-if="auth.user" class="manage-link" href="/manage/profile">管理后台</a>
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
  .header-right {
    display: none;
  }
  .nav-extra :deep(.onboarding-trigger) {
    min-height: 44px;
    justify-content: center;
  }
}
</style>
