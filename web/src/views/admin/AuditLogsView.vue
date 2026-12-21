<template>
  <div>
    <div class="admin-view-head">
      <div>
        <h1 class="page-title">审计日志</h1>
        <p class="page-subtitle">记录登录/登出、用户管理、凭据、仓库、Hook、部署、配置变更与缓存重建等操作。</p>
      </div>
      <el-button :loading="exporting" @click="exportJson">导出当前筛选 (JSON)</el-button>
    </div>

    <div class="inline-form">
      <el-select v-model="actionFilter" clearable placeholder="操作类型" style="width: 190px" @change="reloadFirst">
        <el-option v-for="a in actionOptions" :key="a" :label="a" :value="a" />
      </el-select>
      <el-input v-model="actorFilter" clearable placeholder="操作者（用户名或 ID）" style="width: 200px" @keyup.enter="reloadFirst" @clear="reloadFirst" />
      <el-select v-model="resultFilter" clearable placeholder="结果" style="width: 120px" @change="reloadFirst">
        <el-option label="成功" value="success" />
        <el-option label="失败" value="failure" />
      </el-select>
      <el-button @click="reloadFirst">查询</el-button>
      <span class="faint">共 {{ total }} 条</span>
    </div>

    <div v-if="error" class="error-alert">
      <span>{{ error }}</span>
      <el-button size="small" @click="load">重试</el-button>
    </div>

    <div v-if="loading" class="loading-block">正在加载审计日志…</div>
    <EmptyState v-else-if="items.length === 0" title="没有匹配的审计日志" description="调整筛选条件或等待产生管理操作。" />
    <div v-else class="table-wrap">
      <el-table :data="items" style="width: 100%">
        <el-table-column label="时间" width="170">
          <template #default="{ row }">{{ absoluteTime(row.createdAt) }}</template>
        </el-table-column>
        <el-table-column label="操作者" min-width="120">
          <template #default="{ row }">{{ row.actorUsername || '系统' }}</template>
        </el-table-column>
        <el-table-column prop="action" label="操作" min-width="160">
          <template #default="{ row }"><span class="mono-text">{{ row.action }}</span></template>
        </el-table-column>
        <el-table-column prop="target" label="目标" min-width="160" show-overflow-tooltip />
        <el-table-column label="结果" width="90">
          <template #default="{ row }">
            <span class="badge" :class="row.result === 'success' ? 'badge-7d' : 'badge-24h'">{{ row.result === 'success' ? '成功' : '失败' }}</span>
          </template>
        </el-table-column>
        <el-table-column prop="ip" label="IP" width="130" />
        <el-table-column prop="detail" label="详情" min-width="180" show-overflow-tooltip>
          <template #default="{ row }">{{ row.detail || '—' }}</template>
        </el-table-column>
      </el-table>
    </div>

    <div class="pager">
      <el-pagination v-model:current-page="page" :page-size="pageSize" :total="total" layout="prev, pager, next, total" background @current-change="load" />
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import type { AuditLog } from '@/types'
import { adminExportAudit, adminListAudit } from '@/api'
import { errorMessage } from '@/api/client'
import { absoluteTime } from '@/utils/time'
import EmptyState from '@/components/EmptyState.vue'

const actionOptions = [
  'auth.login',
  'auth.logout',
  'user.init_admin',
  'user.create',
  'user.update',
  'user.delete',
  'user.reset_password',
  'user.toggle',
  'user.approve',
  'profile.update',
  'profile.password_change',
  'session.delete',
  'session.revoke',
  'session.revoke_user',
  'credential.create',
  'credential.update',
  'credential.delete',
  'credential.test',
  'credential.disable',
  'credential.enable',
  'repository.create',
  'repository.update',
  'repository.delete',
  'repository.visibility',
  'repository.transfer',
  'hook.register',
  'hook.delete',
  'hook.sync',
  'deploy.enqueue',
  'deploy.manual',
  'deploy.retry',
  'deploy.success',
  'deploy.failed',
  'deploy.notify',
  'config.update',
  'cache.rebuild',
  'audit.export',
  'migrate.token',
]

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

function filterParams() {
  return {
    action: actionFilter.value || undefined,
    actor: actorFilter.value.trim() || undefined,
    result: resultFilter.value || undefined,
  }
}

async function load() {
  loading.value = true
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

function reloadFirst() {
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
    ElMessage.success(`已导出 ${res.total} 条记录`)
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    exporting.value = false
  }
}

onMounted(load)
</script>

<style scoped>
.pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 14px;
}
</style>
