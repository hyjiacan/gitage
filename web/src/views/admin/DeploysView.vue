<template>
  <div>
    <div class="admin-toolbar">
      <div class="inline-form">
        <el-select v-model="statusFilter" clearable placeholder="全部状态" style="width: 150px" @change="reloadFirst">
          <el-option label="排队中" value="queued" />
          <el-option label="执行中" value="running" />
          <el-option label="成功" value="success" />
          <el-option label="失败" value="failed" />
        </el-select>
        <template v-if="scope === 'admin'">
          <el-input v-model="ownerFilter" clearable placeholder="owner" style="width: 150px" @keyup.enter="reloadFirst" @clear="reloadFirst" />
          <el-input v-model="repoFilter" clearable placeholder="repo" style="width: 150px" @keyup.enter="reloadFirst" @clear="reloadFirst" />
          <el-button @click="reloadFirst">筛选</el-button>
        </template>
      </div>
      <div class="admin-view-head actions-only">
        <div class="actions-row">
          <el-switch v-model="autoRefresh" active-text="自动刷新" />
          <el-button :loading="loading" @click="load()">刷新</el-button>
        </div>
      </div>
    </div>

    <div v-if="scope === 'admin' && auth.isAuditor" class="warning-alert" role="status">
      <span>只读审计员当前仅能查看本人名下的部署任务，无法查看其他用户的任务；全量只读查看范围待管理员确认。</span>
    </div>

    <div v-if="error" class="error-alert" role="alert">
      <span>加载失败：{{ error }}<template v-if="items.length > 0">（当前显示的是上次加载的数据）</template></span>
      <el-button size="small" @click="load()">重试</el-button>
    </div>

    <LoadingState v-if="loading && items.length === 0" text="正在加载部署任务…" :rows="5" />
    <EmptyState v-else-if="!error && items.length === 0" title="没有部署任务" description="推送代码触发 Webhook 或手动部署后会在这里出现任务记录。" />
    <div v-else-if="items.length > 0" class="table-wrap">
      <el-table :data="items" style="width: 100%">
        <el-table-column label="仓库 / 分支" min-width="170">
          <template #default="{ row }">
            <span class="mono-text">{{ row.owner }}/{{ row.repo }}</span>
            <div class="faint mono-text">{{ row.branch }}</div>
          </template>
        </el-table-column>
        <el-table-column label="事件" width="86">
          <template #default="{ row }">{{ eventLabel(row.event) }}</template>
        </el-table-column>
        <el-table-column label="引用" min-width="150" show-overflow-tooltip>
          <template #default="{ row }"><span class="mono-text">{{ row.ref }}</span></template>
        </el-table-column>
        <el-table-column label="状态" width="110">
          <template #default="{ row }">
            <span class="status-pill" :class="`status-${row.status}`"><span class="dot"></span>{{ statusLabel(row.status) }}</span>
            <div v-if="row.attempt > 0" class="faint">重试 {{ row.attempt }} 次</div>
          </template>
        </el-table-column>
        <el-table-column label="进度" min-width="220">
          <template #default="{ row }">
            <div class="deploy-progress">
              <el-progress
                :percentage="deployProgressPercent(row)"
                :status="row.status === 'success' ? 'success' : row.status === 'failed' ? 'exception' : undefined"
                :stroke-width="10"
              />
              <div class="progress-stage">
                <span>{{ deployStageLabel(row.progressStage, row.status) }}</span>
                <span v-if="row.progressDetail" class="faint"> · {{ row.progressDetail }}</span>
              </div>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="提交" width="100">
          <template #default="{ row }"><span class="mono-text faint">{{ row.commitAfter ? row.commitAfter.slice(0, 7) : '—' }}</span></template>
        </el-table-column>
        <el-table-column label="创建时间" width="160">
          <template #default="{ row }"><RelativeTime :date="row.createdAt" /></template>
        </el-table-column>
        <el-table-column label="结束时间" width="160">
          <template #default="{ row }"><RelativeTime :date="row.finishedAt" /></template>
        </el-table-column>
        <el-table-column label="错误信息" min-width="200">
          <template #default="{ row }">
            <span v-if="row.error" class="error-text" :title="row.error">{{ row.error }}</span>
            <span v-else class="faint">—</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="100" fixed="right">
          <template #default="{ row }">
            <el-button v-if="row.status === 'failed' && canRetry" size="small" :loading="retryingId === row.id" @click="retry(row)">重试</el-button>
            <span v-else class="faint">—</span>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <div class="pager">
      <el-pagination v-model:current-page="page" :page-size="pageSize" :total="total" layout="prev, pager, next, total" background @current-change="onPageChange" />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import type { DeployTask } from '@/types'
import type { Scope } from '@/api'
import { listDeployTasks, retryDeployTask } from '@/api'
import { errorMessage } from '@/api/client'
import { deployProgressPercent, deployStageLabel } from '@/utils/deploy'
import EmptyState from '@/components/EmptyState.vue'
import LoadingState from '@/components/LoadingState.vue'
import RelativeTime from '@/components/RelativeTime.vue'
import { useAuthStore } from '@/stores/auth'
import { useMetaStore } from '@/stores/meta'

const props = defineProps<{ scope: Scope }>()
const auth = useAuthStore()
const meta = useMetaStore()
const canRetry = computed(() => {
  if (auth.isAuditor) return false
  if (auth.isAdmin) return true
  if (!meta.userFeaturesEnabled) return false
  return !!auth.user?.trusted
})

const items = ref<DeployTask[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = 20
const loading = ref(true)
const error = ref('')
const statusFilter = ref('')
const ownerFilter = ref('')
const repoFilter = ref('')
const autoRefresh = ref(true)
const retryingId = ref('')
let timer: number | null = null

function statusLabel(s: string): string {
  return { queued: '排队中', running: '执行中', success: '成功', failed: '失败' }[s] || s
}

function eventLabel(e: string): string {
  return { push: '推送', tag: '标签', manual: '手动' }[e] || e
}

async function load(silent = false) {
  if (!silent) loading.value = true
  error.value = ''
  try {
    const res = await listDeployTasks(props.scope, {
      page: page.value,
      pageSize,
      status: statusFilter.value || undefined,
      owner: props.scope === 'admin' ? ownerFilter.value.trim() || undefined : undefined,
      repo: props.scope === 'admin' ? repoFilter.value.trim() || undefined : undefined,
    })
    items.value = res.items || []
    total.value = res.total
    syncTimer()
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

function onPageChange(p: number) {
  page.value = p
  load()
}

function reloadFirst() {
  page.value = 1
  load()
}

async function retry(row: DeployTask) {
  retryingId.value = row.id
  try {
    await retryDeployTask(props.scope, row.id)
    ElMessage.success('已重新入队，稍后自动执行')
    await load(true)
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    retryingId.value = ''
  }
}

function hasActiveTasks(): boolean {
  return items.value.some((t) => t.status === 'queued' || t.status === 'running')
}

function stopTimer() {
  if (timer !== null) {
    window.clearInterval(timer)
    timer = null
  }
}

function syncTimer() {
  if (!autoRefresh.value || !hasActiveTasks()) {
    stopTimer()
    return
  }
  if (timer !== null) return
  timer = window.setInterval(() => {
    if (document.visibilityState !== 'visible') return
    if (!autoRefresh.value || !hasActiveTasks()) {
      stopTimer()
      return
    }
    load(true)
  }, 3000)
}

watch(autoRefresh, () => syncTimer(), { immediate: true })
watch(
  () => props.scope,
  () => {
    page.value = 1
    statusFilter.value = ''
    ownerFilter.value = ''
    repoFilter.value = ''
    load()
  },
)

onMounted(() => {
  meta.load().catch(() => undefined)
  load()
})
onBeforeUnmount(stopTimer)
</script>

<style scoped>
.deploy-progress {
  min-width: 0;
}
.progress-stage {
  margin-top: 4px;
  font-size: 12px;
  line-height: 1.4;
  overflow-wrap: anywhere;
}
.error-text {
  display: -webkit-box;
  max-width: 300px;
  overflow: hidden;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow-wrap: anywhere;
  color: var(--danger);
  font-size: 12px;
}
</style>
