<template>
  <div class="page-container">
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

    <div v-if="unauthorized" class="not-found-block">
      <EmptyState title="请先登录后访问内容" description="站点当前要求登录后才能查看已发布的项目。" :heading-level="2">
        <a href="/manage/login">前往登录</a>
      </EmptyState>
    </div>
    <div v-else-if="error" class="error-alert" role="alert">
      <span>加载失败：{{ error }}</span>
      <el-button size="small" @click="load">重试</el-button>
    </div>
    <LoadingState v-else-if="loading && items.length === 0" text="正在加载项目列表…" :rows="5" />
    <EmptyState v-else-if="items.length === 0" title="没有匹配的项目" :description="appliedUser ? '当前按用户过滤没有结果，可清除过滤条件或确认项目已完成部署。' : '还没有已部署的项目，确认项目已完成部署后再试。'">
      <el-button v-if="appliedUser" @click="clearFilter">清除筛选</el-button>
      <router-link v-else to="/">返回首页</router-link>
    </EmptyState>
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
              <router-link :to="publicProjectPath(item.owner, item.repo, item.branchKey)" :title="`${item.owner}/${item.repo}`">{{ item.owner }}/{{ item.repo }}</router-link>
              <span v-if="item.readme" class="faint mono-text readme-hint" :title="item.readme">{{ item.readme }}</span>
            </td>
            <td><span class="branch-tag mono-text" :title="item.branch">{{ item.branch }}</span></td>
            <td class="desc-cell" :title="description(item)">{{ description(item) || '—' }}</td>
            <td><RelativeTime :date="item.updatedAt" /></td>
          </tr>
        </tbody>
      </table>
    </div>

    <div v-if="!unauthorized && !error && total > pageSize" class="pager">
      <el-pagination
        v-model:current-page="page"
        :page-size="pageSize"
        :total="total"
        layout="prev, pager, next, total"
        background
        @current-change="onPageChange"
      />
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import type { ProjectItem } from '@/types'
import { ApiClientError, errorMessage } from '@/api/client'
import { listProjects } from '@/api'
import { publicProjectPath } from '@/utils/path'
import RelativeTime from '@/components/RelativeTime.vue'
import EmptyState from '@/components/EmptyState.vue'
import LoadingState from '@/components/LoadingState.vue'

const userInput = ref('')
const appliedUser = ref('')
const sortBy = ref('updatedAt')
const page = ref(1)
const pageSize = 20
const items = ref<ProjectItem[]>([])
const total = ref(0)
const loading = ref(true)
const error = ref('')
const unauthorized = ref(false)

function description(item: ProjectItem): string {
  const repo = item.push?.repository
  return repo && typeof repo.description === 'string' ? repo.description : ''
}

function applyFilter() {
  appliedUser.value = userInput.value.trim()
  page.value = 1
  load()
}

function clearFilter() {
  userInput.value = ''
  appliedUser.value = ''
  page.value = 1
  load()
}

function reloadFromFirstPage() {
  page.value = 1
  load()
}

function onPageChange(p: number) {
  page.value = p
  load()
}

async function load() {
  if (items.value.length === 0) loading.value = true
  error.value = ''
  unauthorized.value = false
  try {
    const res = await listProjects({ user: appliedUser.value || undefined, sort: sortBy.value, page: page.value, pageSize })
    items.value = res.items
    total.value = res.total
  } catch (e) {
    items.value = []
    total.value = 0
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
.readme-hint {
  margin-left: 8px;
  overflow-wrap: anywhere;
}
.branch-tag {
  max-width: 220px;
  overflow: hidden;
  text-overflow: ellipsis;
  display: inline-block;
  vertical-align: middle;
}
</style>
