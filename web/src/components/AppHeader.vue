<template>
  <header class="app-header">
    <div class="header-inner">
      <router-link class="brand" to="/" :title="siteName" aria-label="Gitage 首页">{{ siteName }}</router-link>
      <button class="menu-toggle" type="button" :aria-expanded="menuOpen" aria-controls="primary-nav" @click="menuOpen = !menuOpen">
        <span class="menu-bar"></span>
        <span class="menu-bar"></span>
        <span class="menu-bar"></span>
        <span class="sr-only">导航菜单</span>
      </button>
      <nav id="primary-nav" class="primary-nav" :class="{ open: menuOpen }" aria-label="主导航">
        <router-link to="/" exact-active-class="active" @click="menuOpen = false">首页</router-link>
        <router-link to="/projects/" active-class="active" @click="menuOpen = false">项目</router-link>
        <router-link to="/about" active-class="active" @click="menuOpen = false">关于</router-link>
      </nav>
      <div class="header-right">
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

const menuOpen = ref(false)
const meta = useMetaStore()
const auth = useAuthStore()
const siteName = computed(() => meta.info.name || 'Gitage')
</script>

<style scoped>
.app-header {
  position: sticky;
  top: 0;
  z-index: 30;
  background: var(--surface);
  border-bottom: 1px solid var(--border);
}
.header-inner {
  max-width: 1200px;
  margin: 0 auto;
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
.sr-only {
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip: rect(0 0 0 0);
  white-space: nowrap;
}
@media (max-width: 767px) {
  .header-inner {
    padding: 0 16px;
    gap: 12px;
  }
  .brand {
    max-width: 45vw;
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
  }
  .header-right {
    margin-left: 0;
  }
  .manage-link,
  .header-right :deep(.onboarding-trigger) {
    height: 36px;
  }
}
</style>
