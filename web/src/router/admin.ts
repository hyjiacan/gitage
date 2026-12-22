import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'
import { ElMessage } from 'element-plus'
import { clearSessionHint, hasSessionHint, useAuthStore } from '@/stores/auth'
import LoginView from '@/views/admin/LoginView.vue'
import SetupView from '@/views/admin/SetupView.vue'
import AdminLayout from '@/components/AdminLayout.vue'
import ProfileView from '@/views/admin/ProfileView.vue'
import CredentialsView from '@/views/admin/CredentialsView.vue'
import RepositoriesView from '@/views/admin/RepositoriesView.vue'
import DeploysView from '@/views/admin/DeploysView.vue'
import UsersView from '@/views/admin/UsersView.vue'
import SystemSettingsView from '@/views/admin/SystemSettingsView.vue'
import SystemStatusView from '@/views/admin/SystemStatusView.vue'
import AuditLogsView from '@/views/admin/AuditLogsView.vue'

const routes: RouteRecordRaw[] = [
  { path: '/manage/login', name: 'admin-login', component: LoginView, meta: { public: true, title: '登录' } },
  { path: '/manage/setup', name: 'admin-setup', component: SetupView, meta: { public: true, title: '初始化' } },
  {
    path: '/manage',
    component: AdminLayout,
    children: [
      { path: '', redirect: '/manage/profile' },
      { path: 'profile', name: 'me-profile', component: ProfileView, meta: { title: '个人资料' } },
      { path: 'credentials', name: 'me-credentials', component: CredentialsView, props: { scope: 'me' }, meta: { title: '我的凭据' } },
      { path: 'repositories', name: 'me-repositories', component: RepositoriesView, props: { scope: 'me' }, meta: { title: '我的仓库' } },
      { path: 'deploys', name: 'me-deploys', component: DeploysView, props: { scope: 'me' }, meta: { title: '我的部署任务' } },
      { path: 'system/users', name: 'sys-users', component: UsersView, meta: { title: '用户管理', requiresAdmin: true } },
      {
        path: 'system/credentials',
        name: 'sys-credentials',
        component: CredentialsView,
        props: { scope: 'admin' },
        meta: { title: '全部凭据', requiresAdmin: true },
      },
      {
        path: 'system/repositories',
        name: 'sys-repositories',
        component: RepositoriesView,
        props: { scope: 'admin' },
        meta: { title: '全部仓库绑定', requiresAdmin: true },
      },
      {
        path: 'system/deploys',
        name: 'sys-deploys',
        component: DeploysView,
        props: { scope: 'admin' },
        meta: { title: '全部部署任务', requiresAdmin: true },
      },
      { path: 'system/settings', name: 'sys-settings', component: SystemSettingsView, meta: { title: '系统设置', requiresAdmin: true } },
      { path: 'system/status', name: 'sys-status', component: SystemStatusView, meta: { title: '系统状态', requiresAdmin: true } },
      { path: 'system/config', redirect: '/manage/system/settings' },
      { path: 'system/audit-logs', name: 'sys-audit', component: AuditLogsView, meta: { title: '审计日志', requiresAdmin: true } },
    ],
  },
  { path: '/:pathMatch(.*)*', redirect: '/manage/profile' },
]

const router = createRouter({
  history: createWebHistory(),
  routes,
})

router.beforeEach(async (to) => {
  const auth = useAuthStore()
  // Load (or refresh on the public entry pages) setup/provider state.
  if (!auth.providersLoaded || to.path === '/manage/login' || to.path === '/manage/setup') {
    await auth.fetchProviders(true)
  }

  // First-run setup: every route is funneled into the initialization page.
  // Only act once the state is known (providersLoaded) so a transient probe
  // failure never misroutes an initialized site into setup.
  if (auth.providersLoaded && auth.setupRequired) {
    if (to.path === '/manage/setup') return true
    return { path: '/manage/setup' }
  }

  // Setup page is permanently closed once initialization is complete.
  if (to.path === '/manage/setup') {
    if (!auth.providersLoaded) return true
    if (!auth.loaded && hasSessionHint()) await auth.fetchMe()
    return { path: auth.user ? '/manage/profile' : '/manage/login' }
  }

  if (to.meta.public) {
    // On the login page avoid an extra 401 probe for anonymous visitors; only
    // verify the session when a login has been recorded in this browser.
    if (!auth.loaded && hasSessionHint()) await auth.fetchMe()
    if (auth.user) return { path: '/manage/profile' }
    return true
  }

  if (!auth.loaded) await auth.fetchMe()
  if (!auth.user) {
    return { path: '/manage/login', query: { redirect: to.fullPath } }
  }
  if (to.meta.requiresAdmin && auth.user.role !== 'admin' && auth.user.role !== 'auditor') {
    ElMessage.warning('需要管理员权限才能访问该页面')
    return { path: '/manage/profile' }
  }
  return true
})

router.afterEach((to) => {
  const title = typeof to.meta.title === 'string' ? to.meta.title : ''
  document.title = title ? `${title} · 管理 · Gitage` : '管理 · Gitage'
})

export function installUnauthorizedHandler() {
  window.addEventListener('gitage:unauthorized', () => {
    const auth = useAuthStore()
    if (!auth.loaded) return
    const current = router.currentRoute.value.path
    if (current === '/manage/login' || current === '/manage/setup') return
    auth.user = null
    clearSessionHint()
    ElMessage.warning('会话已失效，请重新登录')
    router.replace({ path: '/manage/login', query: { redirect: router.currentRoute.value.fullPath } })
  })
}

export default router
