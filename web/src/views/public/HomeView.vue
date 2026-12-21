<template>
  <div class="page-container">
    <div v-if="unauthorized" class="not-found-block">
      <EmptyState title="请先登录后访问内容" description="站点当前要求登录后才能查看已发布的项目与更新。">
        <a href="/manage/login">前往登录</a>
      </EmptyState>
    </div>
    <div v-else-if="error" class="error-alert">
      <span>加载失败：{{ error }}</span>
      <el-button size="small" @click="load">重试</el-button>
    </div>

    <section v-if="!unauthorized" class="home-section" aria-labelledby="recent-projects-title">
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
                <router-link class="repo-link" :to="branchLink(item)" :title="`${item.owner}/${item.repo}`">{{ item.owner }}/{{ item.repo }}</router-link>
                <span v-if="item.readme" class="faint readme-hint" :title="item.readme">{{ item.readme }}</span>
              </td>
              <td><span class="mono-text branch-tag" :title="item.branch">{{ item.branch }}</span></td>
              <td class="desc-cell" :title="repoDescription(item)">{{ repoDescription(item) || '—' }}</td>
              <td><RelativeTime :date="item.updatedAt" /></td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <section v-if="!unauthorized && recentUpdates.length > 0" class="home-section" aria-labelledby="recent-updates-title">
      <div class="section-head">
        <h2 id="recent-updates-title" class="section-title">最近更新</h2>
        <span class="faint">汇总近期有文件变更的项目</span>
      </div>
      <ul class="update-list">
        <li v-for="u in recentUpdates" :key="`${u.owner}/${u.repo}/${u.branchKey}/${u.path}`" class="update-item">
          <div class="update-main">
            <router-link :to="fileLink(u)" class="update-file" :title="u.path">
              <span class="file-badge">{{ extBadge(u.name) }}</span>
              <span class="update-name" :title="u.name">{{ u.name }}</span>
            </router-link>
            <span class="faint update-path" :title="`${u.owner}/${u.repo} · ${u.branch} · ${u.path}`">{{ u.owner }}/{{ u.repo }} · {{ u.branch }} · {{ u.path }}</span>
            <div class="update-msg" :title="u.meta.message">{{ u.meta.message || '（无提交信息）' }}<span class="faint"> — {{ u.meta.user || '未知作者' }}</span></div>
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
import type { ProjectItem, RecentItem } from '@/types'
import { ApiClientError, errorMessage } from '@/api/client'
import { getRecentUpdates, listProjects } from '@/api'
import { encodePath, publicProjectPath } from '@/utils/path'
import RelativeTime from '@/components/RelativeTime.vue'
import UpdateBadge from '@/components/UpdateBadge.vue'
import EmptyState from '@/components/EmptyState.vue'

interface AggregatedUpdate extends RecentItem {
  owner: string
  repo: string
  branch: string
  branchKey: string
}

const projects = ref<ProjectItem[]>([])
const recentUpdates = ref<AggregatedUpdate[]>([])
const loading = ref(true)
const error = ref('')
const unauthorized = ref(false)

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
  unauthorized.value = false
  try {
    const list = await listProjects({ sort: 'updatedAt', page: 1, pageSize: 16 })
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
    if (e instanceof ApiClientError && (e.status === 401 || e.status === 403)) {
      unauthorized.value = true
    } else {
      error.value = errorMessage(e)
    }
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
.home-section:first-child {
  margin-top: 0;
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
  overflow-wrap: anywhere;
}
.readme-hint {
  overflow-wrap: anywhere;
}
.simple-table {
  table-layout: auto;
}
.simple-table td {
  overflow-wrap: anywhere;
  max-width: 420px;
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
  min-width: 0;
  max-width: 100%;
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
.update-name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 100%;
}
.update-path {
  margin-left: 8px;
  font-family: var(--font-mono);
  overflow-wrap: anywhere;
  word-break: break-word;
}
.update-msg {
  margin-top: 2px;
  color: var(--text-muted);
  font-size: 13px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: min(760px, 100%);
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
