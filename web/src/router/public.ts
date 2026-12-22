import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'
import { useMetaStore } from '@/stores/meta'
import { prefersReducedMotion } from '@/utils/time'
import HomeView from '@/views/public/HomeView.vue'
import ProjectsView from '@/views/public/ProjectsView.vue'
import UserView from '@/views/public/UserView.vue'
import ProjectBranchView from '@/views/public/ProjectBranchView.vue'
import AboutView from '@/views/public/AboutView.vue'
import NotFoundView from '@/views/public/NotFoundView.vue'

const routes: RouteRecordRaw[] = [
  { path: '/', name: 'home', component: HomeView, meta: { title: '首页' } },
  { path: '/projects/', name: 'projects', component: ProjectsView, meta: { title: '项目列表' } },
  { path: '/projects/:user', name: 'user', component: UserView, meta: { title: '用户' } },
  {
    path: '/projects/:user/:project/:branch/:pathMatch(.*)*',
    name: 'branch',
    component: ProjectBranchView,
    meta: { title: '项目' },
  },
  { path: '/about', name: 'about', component: AboutView, meta: { title: '关于' } },
  { path: '/:pathMatch(.*)*', name: 'notfound', component: NotFoundView, meta: { title: '页面不存在' } },
]

const router = createRouter({
  history: createWebHistory(),
  routes,
  scrollBehavior(to, _from, savedPosition) {
    if (savedPosition) return savedPosition
    if (to.hash) return { el: to.hash, behavior: prefersReducedMotion() ? 'auto' : 'smooth' }
    return { top: 0 }
  },
})

router.afterEach((to) => {
  const title = typeof to.meta.title === 'string' ? to.meta.title : ''
  let site = 'Gitage'
  try {
    site = useMetaStore().siteName || 'Gitage'
  } catch {
    // pinia not active yet; the app shell updates the title once meta loads
  }
  document.title = title ? `${title} · ${site}` : site
})

export default router
