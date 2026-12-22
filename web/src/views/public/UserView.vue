<template>
  <div class="page-container">
    <div v-if="unauthorized" class="not-found-block">
      <EmptyState title="请先登录后访问内容" description="站点当前要求登录后才能查看项目内容。" :heading-level="2">
        <a href="/manage/login">前往登录</a>
      </EmptyState>
    </div>
    <div v-else-if="error" class="error-alert" role="alert">
      <span>加载失败：{{ error }}</span>
      <el-button size="small" @click="load">重试</el-button>
    </div>
    <LoadingState v-else-if="loading" text="正在加载…" :rows="4" />
    <EmptyState v-else-if="notFound" title="用户不存在" description="该用户下没有任何已部署的项目。" :heading-level="2">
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
import LoadingState from '@/components/LoadingState.vue'

const route = useRoute()
const user = computed(() => String(route.params.user || ''))
const items = ref<ProjectItem[]>([])
const loading = ref(true)
const error = ref('')
const notFound = ref(false)
const unauthorized = ref(false)
let loadSeq = 0

function description(item: ProjectItem): string {
  const repo = item.push?.repository
  return repo && typeof repo.description === 'string' ? repo.description : ''
}

async function load() {
  const seq = ++loadSeq
  loading.value = true
  error.value = ''
  notFound.value = false
  unauthorized.value = false
  items.value = []
  try {
    const res = await listUserProjects(user.value, { page: 1, pageSize: 100 })
    if (seq !== loadSeq) return
    items.value = res.items
  } catch (e) {
    if (seq !== loadSeq) return
    items.value = []
    if (e instanceof ApiClientError && e.status === 404) {
      notFound.value = true
    } else if (e instanceof ApiClientError && (e.status === 401 || e.status === 403)) {
      unauthorized.value = true
    } else {
      error.value = errorMessage(e)
    }
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

onMounted(load)
watch(user, load)
</script>
