<template>
  <a class="skip-link" href="#main-content">跳到主要内容</a>
  <div class="public-shell">
    <AppHeader />
    <main id="main-content" tabindex="-1">
      <router-view />
    </main>
    <footer class="public-footer">
      <div class="page-container footer-inner">
        <span>Gitage · Git 驱动的内网静态站点与文档服务</span>
        <span class="faint">静态内容来自 <code>/projects</code>，原始文件由 <code>/raw</code> 提供</span>
      </div>
    </footer>
  </div>
</template>

<script setup lang="ts">
import AppHeader from '@/components/AppHeader.vue'
</script>

<style scoped>
.public-shell {
  min-height: 100vh;
  display: flex;
  flex-direction: column;
}
main {
  flex: 1;
  min-width: 0;
}
main:focus {
  outline: none;
}
.public-footer {
  border-top: 1px solid var(--border);
  background: var(--surface);
  margin-top: 32px;
  padding: 16px 0;
  font-size: 12.5px;
  color: var(--text-muted);
}
.footer-inner {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 24px;
  justify-content: space-between;
  padding-top: 0;
  padding-bottom: 0;
}
</style>
