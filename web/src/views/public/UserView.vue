<template>
  <div class="page-container">
    <h1 class="page-title" :title="user">用户：{{ user }}</h1>
    <p class="page-subtitle">该用户下所有已部署的仓库分支。</p>

    <div v-if="unauthorized" class="not-found-block">
      <EmptyState title="请先登录后访问内容" description="站点当前要求登录后才能查看项目内容。">
        <a href="/manage/login">前往登录</a>
      </EmptyState>
    </div>
    <div v-else-if="error" class="error-alert">
      <span>{{ error }}</span>
      <el-button size="small" @click="load">重试</el-button>
    </div>

    <div v-if="unauthorized" />
    <div v-else-if="loading" class="loading-block">正在加载…</div>
    <EmptyState v-else-if="notFound" title="用户不存在" description="该用户下没有任何已部署的项目。">
      <router-link to="/projects/">返回项目列表</router-link>
    </EmptyState>
    <EmptyState v-else-if="items.length === 0" title="该用户还没有项目" description="等待仓库绑定并推送后会在这里显示。" />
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
          <tr v-for="item in items" :key="`${item.repo}/${item.branchKey}`">
            <td>
              <router-link :to="publicProjectPath(item.owner, item.repo, item.branchKey)" :title="item.repo">{{ item.repo }}</router-link>
            </td>
            <td><span class="branch-tag mono-text" :title="item.branch">{{ item.branch }}</span></td>
            <td class="desc-cell" :title="description(item)">{{ description(item) || '—' }}</td>
            <td><RelativeTime :date="item.updatedAt" /></td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import type { ProjectItem } from '@/types'
import { ApiClientError, errorMessage } from '@/api/client'
import { listUserProjects } from '@/api'
import { publicProjectPath } from '@/utils/path'
import RelativeTime from '@/components/RelativeTime.vue'
import EmptyState from '@/components/EmptyState.vue'

const route = useRoute()
const user = computed(() => String(route.params.user || ''))
const items = ref<ProjectItem[]>([])
const loading = ref(true)
const error = ref('')
const notFound = ref(false)
const unauthorized = ref(false)

function description(item: ProjectItem): string {
  const repo = item.push?.repository
  return repo && typeof repo.description === 'string' ? repo.description : ''
}

async function load() {
  loading.value = true
  error.value = ''
  notFound.value = false
  unauthorized.value = false
  try {
    const res = await listUserProjects(user.value, { page: 1, pageSize: 100 })
    items.value = res.items
  } catch (e) {
    if (e instanceof ApiClientError && e.status === 404) {
      notFound.value = true
    } else if (e instanceof ApiClientError && (e.status === 401 || e.status === 403)) {
      unauthorized.value = true
      items.value = []
    } else {
      error.value = errorMessage(e)
    }
  } finally {
    loading.value = false
  }
}

onMounted(load)
watch(user, load)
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
}
.simple-table td {
  padding: 8px 12px;
  border-bottom: 1px solid var(--border);
  overflow-wrap: anywhere;
  max-width: 420px;
}
.simple-table tbody tr:last-child td {
  border-bottom: none;
}
.branch-tag {
  background: var(--surface-muted);
  border: 1px solid var(--border);
  border-radius: var(--radius-sm);
  padding: 1px 6px;
  font-size: 12px;
}
.desc-cell {
  color: var(--text-muted);
  max-width: 360px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
