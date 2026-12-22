<template>
  <a class="skip-link" href="#main-content">跳到主要内容</a>
  <div class="public-shell">
    <AppHeader />
    <div v-if="showAnnouncement" class="announcement-banner" role="region" aria-label="站点公告">
      <div class="announcement-inner">
        <span class="announcement-tag">公告</span>
        <p class="announcement-text">{{ meta.announcement }}</p>
        <button type="button" class="announcement-close" aria-label="关闭公告" @click="dismissAnnouncement">关闭</button>
      </div>
    </div>
    <main id="main-content" tabindex="-1">
      <div v-if="maintenanceBlocked" class="maintenance-screen" role="alert">
        <div class="maintenance-card">
          <h1>{{ meta.info.name || 'Gitage' }} 正在维护</h1>
          <p>{{ meta.maintenanceMessage || '站点维护中，请稍后访问' }}</p>
          <a href="/manage/login">管理员登录</a>
        </div>
      </div>
      <router-view v-else />
    </main>
    <footer class="public-footer">
      <div class="page-container footer-inner">
        <span>{{ siteName }} · Git 驱动的内网静态站点与文档服务</span>
      </div>
    </footer>
    <BackToTop />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import AppHeader from '@/components/AppHeader.vue'
import BackToTop from '@/components/BackToTop.vue'
import { useMetaStore } from '@/stores/meta'
import { hasSessionHint, useAuthStore } from '@/stores/auth'

const route = useRoute()
const meta = useMetaStore()
const auth = useAuthStore()
const dismissedHash = ref('')
const siteName = computed(() => meta.siteName)

watch(
  () => [route.meta.title, siteName.value],
  () => {
    const title = typeof route.meta.title === 'string' ? route.meta.title : ''
    document.title = title ? `${title} · ${siteName.value}` : siteName.value
  },
  { immediate: true },
)

function hashText(text: string): string {
  let h = 0
  for (let i = 0; i < text.length; i++) {
    h = (h * 31 + text.charCodeAt(i)) | 0
  }
  return String(h)
}

const announcementHash = computed(() => (meta.announcement ? hashText(meta.announcement) : ''))
const showAnnouncement = computed(() => {
  if (!meta.announcement) return false
  if (meta.maintenanceMode && !auth.isAdmin) return false
  return dismissedHash.value !== announcementHash.value
})

function dismissAnnouncement() {
  dismissedHash.value = announcementHash.value
  try {
    localStorage.setItem('gitage.announcement.dismissed', announcementHash.value)
  } catch {
    // ignore storage failures
  }
}

const maintenanceBlocked = computed(() => meta.maintenanceMode && !auth.isAdmin)

watch(announcementHash, (h) => {
  if (!h) return
  try {
    dismissedHash.value = localStorage.getItem('gitage.announcement.dismissed') || ''
  } catch {
    dismissedHash.value = ''
  }
})

onMounted(async () => {
  if (hasSessionHint()) {
    await auth.fetchMe()
  }
  await meta.load()
})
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
.announcement-banner {
  background: var(--update-24h-soft);
  border-bottom: 1px solid var(--warning-border);
  color: var(--update-24h);
}
.announcement-inner {
  width: 100%;
  margin: 0;
  padding: 8px 24px;
  display: flex;
  align-items: flex-start;
  gap: 10px;
  font-size: 13px;
  min-width: 0;
}
.announcement-tag {
  flex: none;
  font-weight: 600;
  font-size: 12px;
  border: 1px solid currentColor;
  border-radius: var(--radius-sm);
  padding: 0 5px;
  line-height: 1.6;
  margin-top: 1px;
}
.announcement-text {
  margin: 0;
  flex: 1;
  min-width: 0;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  line-height: 1.6;
}
.announcement-close {
  flex: none;
  appearance: none;
  background: transparent;
  border: 1px solid currentColor;
  border-radius: var(--radius-sm);
  color: inherit;
  font: inherit;
  font-size: 12px;
  padding: 1px 8px;
  cursor: pointer;
  min-height: 24px;
}
.maintenance-screen {
  min-height: 60vh;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 24px;
}
.maintenance-card {
  max-width: 560px;
  width: 100%;
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  padding: 28px;
  overflow-wrap: anywhere;
}
.maintenance-card h1 {
  margin: 0 0 10px;
  font-size: 20px;
}
.maintenance-card p {
  margin: 0 0 16px;
  color: var(--text-muted);
  white-space: pre-wrap;
  line-height: 1.7;
}
.public-footer {
  border-top: 1px solid var(--border);
  background: var(--surface);
  margin-top: 16px;
  padding: 8px 0;
  font-size: 12px;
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
@media (max-width: 767px) {
  .announcement-inner {
    padding: 8px 16px;
  }
}
</style>
