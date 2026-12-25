<template>
  <div>
    <AdminToolbar>
      <template #filters>
        <el-select v-model="actionFilter" clearable filterable placeholder="操作类型" style="width: 180px" @change="reloadFirst">
          <el-option v-for="a in actionOptions" :key="a.value" :label="a.label" :value="a.value" />
        </el-select>
        <el-input v-model="actorFilter" clearable placeholder="操作者（留空查看全部用户）" style="width: 200px" @keyup.enter="reloadFirst" @clear="reloadFirst" />
        <el-select v-model="resultFilter" clearable placeholder="结果" style="width: 100px" @change="reloadFirst">
          <el-option label="成功" value="success" />
          <el-option label="失败" value="failure" />
        </el-select>
        <el-date-picker
          v-model="timeRange"
          type="datetimerange"
          range-separator="至"
          start-placeholder="开始时间"
          end-placeholder="结束时间"
          value-format="YYYY-MM-DDTHH:mm:ss"
          style="width: 300px"
          @change="reloadFirst"
        />
        <el-button @click="reloadFirst">查询</el-button>
        <el-button v-if="hasFilters" link type="primary" @click="clearFilters">清除筛选</el-button>
        <span class="faint">共 {{ total }} 条</span>
      </template>
      <template #actions>
        <el-button :loading="exporting" @click="exportJson">导出当前筛选 (JSON)</el-button>
      </template>
    </AdminToolbar>

    <div v-if="error" class="error-alert" role="alert">
      <span>加载失败：{{ error }}<template v-if="items.length > 0">（当前显示的是上次加载的数据）</template></span>
      <el-button size="small" @click="load()">重试</el-button>
    </div>

    <LoadingState v-if="loading && items.length === 0" text="正在加载审计日志…" :rows="5" />
    <EmptyState v-else-if="!error && items.length === 0" title="没有匹配的审计日志" :description="hasFilters ? '当前筛选条件下没有记录，可清除筛选条件查看全部。' : '调整筛选条件或等待产生管理操作。'">
      <el-button v-if="hasFilters" @click="clearFilters">清除筛选</el-button>
    </EmptyState>
    <div v-else-if="items.length > 0" class="table-wrap">
      <el-table :data="items" style="width: 100%">
        <el-table-column label="时间" width="170">
          <template #default="{ row }">{{ absoluteTime(row.createdAt) }}</template>
        </el-table-column>
        <el-table-column label="操作者" min-width="120">
          <template #default="{ row }">{{ row.actorUsername || '系统' }}</template>
        </el-table-column>
        <el-table-column prop="action" label="操作" min-width="170">
          <template #default="{ row }">
            <span class="action-label">{{ actionLabel(row.action) }}</span>
            <span class="faint mono-text action-code" :title="`原始操作码：${row.action}`">{{ row.action }}</span>
          </template>
        </el-table-column>
        <el-table-column prop="target" label="目标" min-width="150" show-overflow-tooltip />
        <el-table-column label="结果" width="86">
          <template #default="{ row }">
            <span class="badge" :class="row.result === 'success' ? 'badge-success' : 'badge-danger'">{{ row.result === 'success' ? '成功' : '失败' }}</span>
          </template>
        </el-table-column>
        <el-table-column prop="ip" label="IP" width="130" />
        <el-table-column prop="detail" label="详情" min-width="170" show-overflow-tooltip>
          <template #default="{ row }">{{ row.detail || '—' }}</template>
        </el-table-column>
      </el-table>
    </div>

    <div v-if="!error && total > pageSize" class="pager">
      <el-pagination v-model:current-page="page" :page-size="pageSize" :total="total" layout="prev, pager, next, total" background @current-change="onPageChange" />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import type { AuditLog } from '@/types'
import { adminExportAudit, adminListAudit } from '@/api'
import { errorMessage } from '@/api/client'
import { absoluteTime } from '@/utils/time'
import AdminToolbar from '@/components/AdminToolbar.vue'
import EmptyState from '@/components/EmptyState.vue'
import LoadingState from '@/components/LoadingState.vue'

const actionLabels: Record<string, string> = {
  'auth.login': '用户登录',
  'auth.logout': '用户登出',
  'user.init_admin': '初始化管理员',
  'user.create': '创建用户',
  'user.update': '更新用户',
  'user.delete': '删除用户',
  'user.reset_password': '重置密码',
  'user.toggle': '启用/禁用用户',
  'user.approve': '批准注册用户',
  'profile.update': '更新个人资料',
  'profile.password_change': '修改密码',
  'session.delete': '注销会话',
  'session.revoke': '强制下线会话',
  'session.revoke_user': '强制下线用户全部会话',
  'credential.create': '创建凭据',
  'credential.update': '更新凭据',
  'credential.delete': '删除凭据',
  'credential.test': '测试凭据',
  'credential.disable': '禁用凭据',
  'credential.enable': '启用凭据',
  'repository.create': '创建仓库绑定',
  'repository.update': '更新仓库绑定',
  'repository.delete': '解绑仓库',
  'repository.visibility': '修改仓库可见性',
  'repository.transfer': '转移仓库归属',
  'hook.register': '注册 Webhook',
  'hook.delete': '删除 Webhook',
  'hook.sync': '同步 Webhook',
  'deploy.enqueue': '部署入队',
  'deploy.manual': '手动部署',
  'deploy.retry': '重试部署',
  'deploy.success': '部署成功',
  'deploy.failed': '部署失败',
  'deploy.notify': '部署失败通知',
  'config.update': '更新系统配置',
  'cache.rebuild': '重建缓存',
  'audit.export': '导出审计日志',
  'migrate.token': '迁移令牌',
}

const actionOptions = Object.entries(actionLabels).map(([value, label]) => ({ value, label: `${label}（${value}）` }))

const items = ref<AuditLog[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = 20
const loading = ref(true)
const error = ref('')
const exporting = ref(false)
const actionFilter = ref('')
const actorFilter = ref('')
const resultFilter = ref('')
const timeRange = ref<[string, string] | null>(null)

const hasFilters = computed(
  () => !!actionFilter.value || !!actorFilter.value.trim() || !!resultFilter.value || !!(timeRange.value && timeRange.value.length === 2),
)

function actionLabel(action: string): string {
  return actionLabels[action] || action
}

function filterParams() {
  const [from, to] = timeRange.value && timeRange.value.length === 2 ? timeRange.value : ['', '']
  const toIso = (v: string) => {
    if (!v) return undefined
    const d = new Date(v)
    return Number.isNaN(d.getTime()) ? v : d.toISOString()
  }
  return {
    action: actionFilter.value || undefined,
    actor: actorFilter.value.trim() || undefined,
    result: resultFilter.value || undefined,
    from: toIso(from),
    to: toIso(to),
  }
}

async function load() {
  if (items.value.length === 0) loading.value = true
  error.value = ''
  try {
    const res = await adminListAudit({ ...filterParams(), page: page.value, pageSize })
    items.value = res.items
    total.value = res.total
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

function clearFilters() {
  actionFilter.value = ''
  actorFilter.value = ''
  resultFilter.value = ''
  timeRange.value = null
  page.value = 1
  load()
}

async function exportJson() {
  exporting.value = true
  try {
    const res = await adminExportAudit(filterParams())
    const blob = new Blob([JSON.stringify(res, null, 2)], { type: 'application/json' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `gitage-audit-${new Date().toISOString().slice(0, 19).replace(/[:T]/g, '-')}.json`
    document.body.appendChild(a)
    a.click()
    a.remove()
    URL.revokeObjectURL(url)
    if (res.truncated) {
      ElMessage({
        type: 'warning',
        duration: 6000,
        message: `导出记录已截断：共匹配 ${res.matchedTotal} 条，仅导出前 ${res.total} 条（上限 ${res.limit} 条），请缩小时间范围或筛选条件后重试。`,
      })
    } else {
      ElMessage.success(`已导出 ${res.total} 条记录`)
    }
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    exporting.value = false
  }
}

onMounted(load)
</script>

<style scoped>
.action-label {
  display: block;
}
.action-code {
  display: block;
  font-size: 11px;
  overflow-wrap: anywhere;
}
</style>
