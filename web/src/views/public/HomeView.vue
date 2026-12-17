<template>
  <div class="page-container">
    <h1 class="page-title">{{ meta?.name || 'Gitage' }}</h1>
    <p class="page-subtitle">{{ meta?.description || 'Git 驱动的内网静态站点与文档服务' }}</p>

    <div v-if="error" class="error-alert">
      <span>加载失败：{{ error }}</span>
      <el-button size="small" @click="load">重试</el-button>
    </div>

    <section class="home-section" aria-labelledby="recent-projects-title">
      <div class="section-head">
        <h2 id="recent-projects-title" class="section-title">最近项目</h2>
        <router-link to="/projects/">查看全部项目</router-link>
      </div>
      <div v-if="loading" class="loading-block">正在加载项目…</div>
      <EmptyState v-else-if="projects.length === 0" title="还没有已部署的项目" description="在 Git 平台推送代码并配置仓库绑定后，项目会出现在这里。" />
      <div v-else class="table-wrap">
        <table class="simple-table">
          <thead>
            <tr>
              <th scope="col">仓库</th>
              <th scope="col">分支</th>
              <th scope="col">说明</th>
              <th scope="col">最近更新</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="item in projects" :key="`${item.owner}/${item.repo}/${item.branchKey}`">
              <td>
                <router-link class="repo-link" :to="branchLink(item)">{{ item.owner }}/{{ item.repo }}</router-link>
                <span v-if="item.readme" class="faint readme-hint">{{ item.readme }}</span>
              </td>
              <td><span class="mono-text branch-tag">{{ item.branch }}</span></td>
              <td class="desc-cell">{{ repoDescription(item) || '—' }}</td>
              <td><RelativeTime :date="item.updatedAt" /></td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <section v-if="recentUpdates.length > 0" class="home-section" aria-labelledby="recent-updates-title">
      <div class="section-head">
        <h2 id="recent-updates-title" class="section-title">最近更新</h2>
        <span class="faint">汇总近期有文件变更的项目</span>
      </div>
      <ul class="update-list">
        <li v-for="u in recentUpdates" :key="`${u.owner}/${u.repo}/${u.branchKey}/${u.path}`" class="update-item">
          <div class="update-main">
            <router-link :to="fileLink(u)" class="update-file">
              <span class="file-badge">{{ extBadge(u.name) }}</span>
              <span class="update-name">{{ u.name }}</span>
            </router-link>
            <span class="faint update-path">{{ u.owner }}/{{ u.repo }} · {{ u.branch }} · {{ u.path }}</span>
            <div class="update-msg">{{ u.meta.message || '（无提交信息）' }}<span class="faint"> — {{ u.meta.user || '未知作者' }}</span></div>
          </div>
          <div class="update-side">
            <UpdateBadge :date="u.meta.date" />
            <RelativeTime :date="u.meta.date" />
          </div>
        </li>
      </ul>
    </section>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import type { MetaInfo, ProjectItem, RecentItem } from '@/types'
import { errorMessage } from '@/api/client'
import { getMeta, getRecentUpdates, listProjects } from '@/api'
import { encodePath, publicProjectPath } from '@/utils/path'
import RelativeTime from '@/components/RelativeTime.vue'
import UpdateBadge from '@/components/UpdateBadge.vue'
import EmptyState from '@/components/EmptyState.vue'
import { isWithinHours } from '@/utils/time'

interface AggregatedUpdate extends RecentItem {
  owner: string
  repo: string
  branch: string
  branchKey: string
}

const meta = ref<MetaInfo | null>(null)
const projects = ref<ProjectItem[]>([])
const recentUpdates = ref<AggregatedUpdate[]>([])
const loading = ref(true)
const error = ref('')

function branchLink(item: ProjectItem): string {
  return publicProjectPath(item.owner, item.repo, item.branchKey)
}

function fileLink(u: AggregatedUpdate): string {
  // Only link when the file lives under the content root already (recent updates are relative to content root).
  return publicProjectPath(u.owner, u.repo, u.branchKey, u.path)
}

function repoDescription(item: ProjectItem): string {
  const repo = item.push?.repository
  if (repo && typeof repo.description === 'string') return repo.description
  return ''
}

function extBadge(name: string): string {
  const idx = name.lastIndexOf('.')
  if (idx <= 0) return 'FILE'
  return name.slice(idx + 1).toUpperCase().slice(0, 4)
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    const [m, list] = await Promise.all([getMeta().catch(() => null), listProjects({ sort: 'updatedAt', page: 1, pageSize: 16 })])
    meta.value = m
    projects.value = list.items
    // Aggregate recent updates for top branches with bounded concurrency (max 4) and silent fallback.
    const targets = list.items.slice(0, 8)
    const aggregated: AggregatedUpdate[] = []
    for (let i = 0; i < targets.length; i += 4) {
      const chunk = targets.slice(i, i + 4)
      const results = await Promise.allSettled(
        chunk.map((p) => getRecentUpdates(p.owner, p.repo, p.branchKey, 3)),
      )
      results.forEach((res, idx) => {
        if (res.status === 'fulfilled') {
          const p = chunk[idx]
          for (const item of res.value.items) {
            aggregated.push({ ...item, owner: p.owner, repo: p.repo, branch: p.branch, branchKey: p.branchKey })
          }
        }
      })
    }
    aggregated.sort((a, b) => (b.meta.date || '').localeCompare(a.meta.date || ''))
    recentUpdates.value = aggregated.slice(0, 10)
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>

<style scoped>
.home-section {
  margin-top: 28px;
}
.section-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 10px;
}
.section-head .section-title {
  margin: 0;
}
.section-head a {
  font-size: 13px;
}
.simple-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 13.5px;
}
.simple-table th {
  text-align: left;
  font-weight: 600;
  font-size: 12.5px;
  color: #3f3f46;
  background: var(--surface-muted);
  padding: 8px 12px;
  border-bottom: 1px solid var(--border);
  white-space: nowrap;
}
.simple-table td {
  padding: 8px 12px;
  border-bottom: 1px solid var(--border);
  vertical-align: middle;
}
.simple-table tbody tr:last-child td {
  border-bottom: none;
}
.simple-table tbody tr:hover {
  background: #f7f7f5;
}
.repo-link {
  font-weight: 500;
}
.readme-hint {
  margin-left: 8px;
  font-family: var(--font-mono);
}
.branch-tag {
  background: var(--surface-muted);
  border: 1px solid var(--border);
  border-radius: var(--radius-sm);
  padding: 1px 6px;
  font-size: 12px;
  white-space: nowrap;
}
.desc-cell {
  color: var(--text-muted);
  max-width: 360px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.update-list {
  list-style: none;
  margin: 0;
  padding: 0;
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
}
.update-item {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  padding: 10px 12px;
  border-bottom: 1px solid var(--border);
}
.update-item:last-child {
  border-bottom: none;
}
.update-main {
  min-width: 0;
}
.update-file {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-weight: 500;
  color: var(--text);
}
.update-file:hover {
  color: var(--primary);
}
.file-badge {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 34px;
  height: 20px;
  padding: 0 4px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border);
  background: var(--surface-muted);
  font-family: var(--font-mono);
  font-size: 10px;
  color: var(--text-muted);
}
.update-path {
  margin-left: 8px;
  font-family: var(--font-mono);
}
.update-msg {
  margin-top: 2px;
  color: var(--text-muted);
  font-size: 13px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 760px;
}
.update-side {
  display: flex;
  align-items: center;
  gap: 8px;
  flex: none;
}
@media (max-width: 767px) {
  .update-item {
    flex-direction: column;
    gap: 4px;
  }
  .update-path {
    display: block;
    margin-left: 0;
  }
}
</style>
