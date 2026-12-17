import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'
import { ElMessage } from 'element-plus'
import { useAuthStore } from '@/stores/auth'
import LoginView from '@/views/admin/LoginView.vue'
import AdminLayout from '@/components/AdminLayout.vue'
import ProfileView from '@/views/admin/ProfileView.vue'
import CredentialsView from '@/views/admin/CredentialsView.vue'
import RepositoriesView from '@/views/admin/RepositoriesView.vue'
import DeploysView from '@/views/admin/DeploysView.vue'
import UsersView from '@/views/admin/UsersView.vue'
import SystemConfigView from '@/views/admin/SystemConfigView.vue'
import AuditLogsView from '@/views/admin/AuditLogsView.vue'

const routes: RouteRecordRaw[] = [
  { path: '/manage/login', name: 'admin-login', component: LoginView, meta: { public: true, title: '登录' } },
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
      { path: 'system/config', name: 'sys-config', component: SystemConfigView, meta: { title: '系统配置', requiresAdmin: true } },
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
  if (to.meta.public) {
    if (auth.loaded && auth.user) return { path: '/manage/profile' }
    return true
  }
  if (!auth.loaded) await auth.fetchMe()
  if (!auth.user) {
    return { path: '/manage/login', query: { redirect: to.fullPath } }
  }
  if (to.meta.requiresAdmin && auth.user.role !== 'admin') {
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
    if (router.currentRoute.value.path === '/manage/login') return
    auth.user = null
    ElMessage.warning('会话已失效，请重新登录')
    router.replace({ path: '/manage/login', query: { redirect: router.currentRoute.value.fullPath } })
  })
}

export default router
