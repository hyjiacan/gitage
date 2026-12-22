<template>
  <div class="admin-shell">
    <a class="skip-link" href="#admin-content">跳到主要内容</a>
    <aside
      id="admin-side"
      ref="sideEl"
      class="admin-side"
      :class="{ open: sideOpen }"
      aria-label="管理导航"
      @keydown="onSideKeydown"
    >
      <div class="side-brand">
        <a href="/" class="brand-name">{{ meta.siteName }}</a>
        <span class="faint">管理后台</span>
      </div>
      <nav class="side-nav">
        <div class="nav-group-title">{{ auth.isAuditor ? '账号（只读）' : '我的管理' }}</div>
        <router-link to="/manage/profile" active-class="active" @click="closeSide(false)">个人资料</router-link>
        <template v-if="!auth.isAuditor">
          <router-link to="/manage/credentials" active-class="active" @click="closeSide(false)">我的凭据</router-link>
          <router-link to="/manage/repositories" active-class="active" @click="closeSide(false)">我的仓库</router-link>
          <router-link to="/manage/deploys" active-class="active" @click="closeSide(false)">我的部署任务</router-link>
        </template>

        <template v-if="auth.isStaff">
          <div class="nav-group-title">系统管理{{ auth.isAuditor ? '（只读）' : '' }}</div>
          <router-link to="/manage/system/users" active-class="active" @click="closeSide(false)">
            {{ auth.isAuditor ? '用户管理（只读）' : '用户管理' }}
          </router-link>
          <router-link
            to="/manage/system/credentials"
            active-class="active"
            :title="auth.isAuditor ? '只读审计员当前仅可查看本人名下的凭据' : ''"
            @click="closeSide(false)"
          >
            {{ auth.isAuditor ? '凭据（本人范围）' : '全部凭据' }}
          </router-link>
          <router-link
            to="/manage/system/repositories"
            active-class="active"
            :title="auth.isAuditor ? '只读审计员当前仅可查看本人名下的仓库绑定' : ''"
            @click="closeSide(false)"
          >
            {{ auth.isAuditor ? '仓库绑定（本人范围）' : '全部仓库绑定' }}
          </router-link>
          <router-link
            to="/manage/system/deploys"
            active-class="active"
            :title="auth.isAuditor ? '只读审计员当前仅可查看本人名下的部署任务' : ''"
            @click="closeSide(false)"
          >
            {{ auth.isAuditor ? '部署任务（本人范围）' : '全部部署任务' }}
          </router-link>
          <router-link to="/manage/system/settings" active-class="active" @click="closeSide(false)">系统设置</router-link>
          <router-link to="/manage/system/status" active-class="active" @click="closeSide(false)">系统状态</router-link>
          <router-link to="/manage/system/audit-logs" active-class="active" @click="closeSide(false)">审计日志</router-link>
        </template>
        <div class="side-extra">
          <OnboardingGuide
            scope="admin"
            :user-id="auth.user?.id"
            :role="auth.user?.role"
            button-class="side-guide-btn"
            trigger-text="使用引导"
          />
          <a href="/" class="side-action">返回站点</a>
          <ThemeToggle labeled />
          <el-button size="small" class="side-action-btn" @click="logout">退出登录</el-button>
        </div>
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
    <div v-if="sideOpen" class="side-backdrop" aria-hidden="true" @click="closeSide()"></div>

    <div class="admin-main">
      <header class="admin-topbar">
        <button
          ref="toggleEl"
          type="button"
          class="side-toggle"
          :aria-expanded="sideOpen"
          aria-controls="admin-side"
          :aria-label="sideOpen ? '关闭导航' : '打开导航'"
          @click="sideOpen ? closeSide() : openSide()"
        >
          <span class="bar"></span><span class="bar"></span><span class="bar"></span>
        </button>
        <span class="topbar-title" :title="title">{{ title }}</span>
        <span v-if="auth.isAuditor" class="badge badge-info topbar-badge">只读审计员</span>
        <span class="spacer"></span>
        <div
          v-if="auth.user"
          class="topbar-user"
          :title="userTitle"
          :aria-label="`当前登录用户：${displayName}，${roleLabel}`"
        >
          <span class="topbar-user-name">{{ displayName }}</span>
          <span class="topbar-user-role">{{ roleLabel }}</span>
        </div>
        <div class="topbar-desktop">
          <ThemeToggle />
          <OnboardingGuide
            scope="admin"
            :user-id="auth.user?.id"
            :role="auth.user?.role"
            button-class="topbar-guide-btn"
            trigger-text="使用引导"
          />
          <a href="/" class="topbar-link">返回站点</a>
          <el-button size="small" @click="logout">退出登录</el-button>
        </div>
      </header>
      <main id="admin-content" class="admin-content" tabindex="-1">
        <router-view />
      </main>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import { useMetaStore } from '@/stores/meta'
import OnboardingGuide from '@/components/OnboardingGuide.vue'
import ThemeToggle from '@/components/ThemeToggle.vue'

const auth = useAuthStore()
const meta = useMetaStore()
const route = useRoute()
const router = useRouter()
const sideOpen = ref(false)
const sideEl = ref<HTMLElement | null>(null)
const toggleEl = ref<HTMLButtonElement | null>(null)

const auditorTitles: Record<string, string> = {
  'sys-users': '用户管理（只读）',
  'sys-credentials': '凭据（本人范围，只读）',
  'sys-repositories': '仓库绑定（本人范围，只读）',
  'sys-deploys': '部署任务（本人范围，只读）',
  'sys-settings': '系统设置（只读）',
  'sys-status': '系统状态（只读）',
  'sys-audit': '审计日志（只读）',
}

const title = computed(() => {
  const base = typeof route.meta.title === 'string' ? route.meta.title : '管理'
  if (auth.isAuditor && typeof route.name === 'string' && auditorTitles[route.name]) return auditorTitles[route.name]
  return base
})
const roleLabel = computed(() => {
  const role = auth.user?.role
  if (role === 'admin') return '管理员'
  if (role === 'auditor') return '只读审计员'
  return '普通用户'
})
const displayName = computed(() => auth.user?.displayName || auth.user?.username || '')
const userTitle = computed(() => {
  if (!auth.user) return ''
  const account = auth.user.username && auth.user.username !== displayName.value ? `（${auth.user.username}）` : ''
  return `当前登录用户：${displayName.value}${account} · ${roleLabel.value}`
})

function sideFocusable(): HTMLElement[] {
  if (!sideEl.value) return []
  return Array.from(
    sideEl.value.querySelectorAll<HTMLElement>('a[href], button:not([disabled]), input:not([disabled]), [tabindex]:not([tabindex="-1"])'),
  ).filter((el) => el.offsetParent !== null)
}

function openSide() {
  sideOpen.value = true
  nextTick(() => {
    const focusables = sideFocusable()
    ;(focusables[0] || sideEl.value)?.focus()
  })
}

function closeSide(restoreFocus = true) {
  if (!sideOpen.value) return
  sideOpen.value = false
  if (restoreFocus) nextTick(() => toggleEl.value?.focus())
}

function onSideKeydown(e: KeyboardEvent) {
  if (!sideOpen.value) return
  if (e.key === 'Escape') {
    e.stopPropagation()
    closeSide()
    return
  }
  if (e.key !== 'Tab') return
  const focusables = sideFocusable()
  if (focusables.length === 0) {
    e.preventDefault()
    return
  }
  const first = focusables[0]
  const last = focusables[focusables.length - 1]
  const active = document.activeElement as HTMLElement | null
  if (e.shiftKey) {
    if (active === first || !sideEl.value?.contains(active)) {
      e.preventDefault()
      last.focus()
    }
  } else if (active === last) {
    e.preventDefault()
    first.focus()
  }
}

function onGlobalKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && sideOpen.value) closeSide()
}

watch(sideOpen, (open) => {
  document.body.style.overflow = open ? 'hidden' : ''
})

onMounted(() => {
  meta.load().catch(() => undefined)
  window.addEventListener('keydown', onGlobalKeydown)
})

watch(
  [() => route.meta.title, title, () => meta.siteName],
  () => {
    const base = title.value || '管理'
    document.title = `${base} · 管理 · ${meta.siteName || 'Gitage'}`
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onGlobalKeydown)
  document.body.style.overflow = ''
})

watch(
  () => route.fullPath,
  () => {
    if (sideOpen.value) closeSide(false)
  },
)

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
  z-index: var(--z-drawer, 130);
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
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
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
  font-size: 12px;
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
  font-size: 13px;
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
.side-extra {
  display: none;
}
.side-user {
  padding: 12px 16px;
  border-top: 1px solid var(--border);
  font-size: 12px;
}
.user-name {
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 13px;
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
  z-index: var(--z-header, 30);
}
.topbar-title {
  font-weight: 600;
  font-size: 14px;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.topbar-badge {
  flex: none;
}
.topbar-user {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  max-width: 220px;
  flex: 0 1 auto;
  padding: 4px 10px;
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  background: var(--surface-muted);
  font-size: 13px;
  line-height: 1.2;
}
.topbar-user-name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-weight: 600;
  color: var(--text);
}
.topbar-user-role {
  flex: none;
  font-size: 11px;
  color: var(--text-faint);
  white-space: nowrap;
}
.topbar-desktop {
  display: flex;
  align-items: center;
  gap: 12px;
}
.topbar-guide-btn {
  height: 26px;
  font-size: 12px;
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
  font-size: 12px;
  color: var(--warning);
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
  width: 36px;
  height: 36px;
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
  max-width: none;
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
    z-index: var(--z-drawer-backdrop, 129);
  }
  .side-toggle {
    display: flex;
  }
  .admin-topbar {
    padding: 0 12px;
    gap: 8px;
  }
  .topbar-desktop {
    display: none;
  }
  .topbar-user {
    max-width: 132px;
    padding: 4px 8px;
  }
  .topbar-user-role {
    display: none;
  }
  .side-extra {
    display: flex;
    flex-direction: column;
    gap: 8px;
    margin-top: 14px;
    padding-top: 12px;
    border-top: 1px solid var(--border);
  }
  .side-extra :deep(.onboarding-trigger) {
    min-height: 44px;
    width: 100%;
    justify-content: center;
  }
  .side-action {
    display: flex;
    align-items: center;
    min-height: 44px;
    padding: 6px 10px;
    border: 1px solid var(--border-strong);
    border-radius: var(--radius-md);
    color: var(--text);
    font-size: 13px;
    justify-content: center;
  }
  .side-action-btn {
    min-height: 44px;
  }
  .side-nav a {
    min-height: 44px;
    display: flex;
    align-items: center;
    padding: 8px 10px;
    font-size: 14px;
  }
  .admin-content {
    padding: 14px;
  }
}
</style>
