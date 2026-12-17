<template>
  <div class="page-container">
    <h1 class="page-title">项目列表</h1>
    <p class="page-subtitle">所有已部署的仓库分支。可按用户过滤、按更新时间或名称排序。</p>

    <div class="toolbar">
      <el-input v-model="userInput" placeholder="按用户（owner）过滤，留空显示全部" clearable style="max-width: 280px" @keyup.enter="applyFilter" @clear="applyFilter" />
      <el-button @click="applyFilter">筛选</el-button>
      <el-select v-model="sortBy" style="width: 160px" @change="reloadFromFirstPage">
        <el-option label="按最近更新" value="updatedAt" />
        <el-option label="按名称" value="name" />
      </el-select>
      <span class="spacer"></span>
      <span class="faint">共 {{ total }} 个分支</span>
    </div>

    <div v-if="error" class="error-alert">
      <span>加载失败：{{ error }}</span>
      <el-button size="small" @click="load">重试</el-button>
    </div>

    <div v-if="loading" class="loading-block">正在加载项目列表…</div>
    <EmptyState v-else-if="items.length === 0" title="没有匹配的项目" description="尝试清空用户过滤条件，或确认项目已完成部署。" />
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
          <tr v-for="item in items" :key="`${item.owner}/${item.repo}/${item.branchKey}`">
            <td>
              <router-link :to="publicProjectPath(item.owner, item.repo, item.branchKey)">{{ item.owner }}/{{ item.repo }}</router-link>
              <span v-if="item.readme" class="faint mono-text readme-hint">{{ item.readme }}</span>
            </td>
            <td><span class="branch-tag mono-text">{{ item.branch }}</span></td>
            <td class="desc-cell">{{ description(item) || '—' }}</td>
            <td><RelativeTime :date="item.updatedAt" /></td>
          </tr>
        </tbody>
      </table>
    </div>

    <div class="pager">
      <el-pagination
        v-model:current-page="page"
        :page-size="pageSize"
        :total="total"
        layout="prev, pager, next, total"
        background
        @current-change="load"
      />
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import type { ProjectItem } from '@/types'
import { errorMessage } from '@/api/client'
import { listProjects } from '@/api'
import { publicProjectPath } from '@/utils/path'
import RelativeTime from '@/components/RelativeTime.vue'
import EmptyState from '@/components/EmptyState.vue'

const userInput = ref('')
const appliedUser = ref('')
const sortBy = ref('updatedAt')
const page = ref(1)
const pageSize = 20
const items = ref<ProjectItem[]>([])
const total = ref(0)
const loading = ref(true)
const error = ref('')

function description(item: ProjectItem): string {
  const repo = item.push?.repository
  return repo && typeof repo.description === 'string' ? repo.description : ''
}

function applyFilter() {
  appliedUser.value = userInput.value.trim()
  page.value = 1
  load()
}

function reloadFromFirstPage() {
  page.value = 1
  load()
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    const res = await listProjects({ user: appliedUser.value || undefined, sort: sortBy.value, page: page.value, pageSize })
    items.value = res.items
    total.value = res.total
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>

<style scoped>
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
.readme-hint {
  margin-left: 8px;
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
.pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 14px;
}
</style>
