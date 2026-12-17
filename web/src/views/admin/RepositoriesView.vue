<template>
  <div>
    <div class="admin-view-head">
      <div>
        <h1 class="page-title">{{ scope === 'admin' ? '全部仓库绑定' : '我的仓库' }}</h1>
        <p class="page-subtitle">仓库与分支绑定、Webhook 注册（每仓库自动生成 Secret）、只读查看 gitage.config.json 与手动部署。</p>
      </div>
      <el-button type="primary" @click="openCreate">新增仓库绑定</el-button>
    </div>

    <div v-if="error" class="error-alert">
      <span>{{ error }}</span>
      <el-button size="small" @click="load">重试</el-button>
    </div>

    <div v-if="loading" class="loading-block">正在加载仓库绑定…</div>
    <EmptyState v-else-if="items.length === 0" title="还没有仓库绑定" description="先创建平台凭据，再绑定仓库并注册 Webhook。">
      <el-button type="primary" @click="openCreate">新增仓库绑定</el-button>
    </EmptyState>
    <div v-else class="table-wrap">
      <el-table :data="items" style="width: 100%">
        <el-table-column label="仓库" min-width="180">
          <template #default="{ row }">
            <span class="mono-text">{{ row.owner }}/{{ row.repo }}</span>
          </template>
        </el-table-column>
        <el-table-column label="分支" min-width="130">
          <template #default="{ row }">
            <span class="mono-text">{{ row.branch }}</span>
            <div v-if="row.branchKey !== row.branch" class="faint mono-text">路径：{{ row.branchKey }}</div>
          </template>
        </el-table-column>
        <el-table-column label="凭据" min-width="160">
          <template #default="{ row }">
            <div>{{ row.credentialName || row.credentialId }}</div>
            <div class="faint">{{ row.platform }}</div>
          </template>
        </el-table-column>
        <el-table-column label="Hook" min-width="180">
          <template #default="{ row }">
            <template v-if="row.webhookId">
              <span class="status-pill status-success"><span class="dot"></span>已注册</span>
              <div class="faint mono-text">ID: {{ row.webhookId }}</div>
            </template>
            <span v-else class="status-pill"><span class="dot"></span>未注册</span>
          </template>
        </el-table-column>
        <el-table-column v-if="scope === 'admin'" label="归属" width="100">
          <template #default="{ row }">{{ row.ownerUserId ? '用户创建' : '系统' }}</template>
        </el-table-column>
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <span v-if="row.enabled" class="badge badge-7d">启用</span>
            <span v-else class="badge" style="background: var(--surface-muted); color: var(--text-muted)">禁用</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="330" fixed="right">
          <template #default="{ row }">
            <div class="actions-row">
              <el-button size="small" :loading="busyId === row.id" @click="onRegisterHook(row)">{{ row.webhookId ? '更新 Hook' : '注册 Hook' }}</el-button>
              <el-button v-if="row.webhookId" size="small" :disabled="busyId === row.id" @click="onDeleteHook(row)">删除 Hook</el-button>
              <el-button size="small" @click="onViewConfig(row)">查看配置</el-button>
              <el-button size="small" type="primary" plain :disabled="!row.enabled" @click="onDeploy(row)">手动部署</el-button>
              <el-button size="small" @click="openEdit(row)">编辑</el-button>
              <el-button size="small" type="danger" link @click="openUnlink(row)">解绑</el-button>
            </div>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <!-- Create dialog -->
    <el-dialog v-model="createOpen" title="新增仓库绑定" width="520px">
      <el-form label-position="top" @submit.prevent>
        <el-form-item label="平台凭据" required>
          <el-select v-model="createForm.credentialId" placeholder="选择凭据" style="width: 100%">
            <el-option v-for="c in credentials" :key="c.id" :label="`${c.name}（${c.platform} · ${c.baseUrl}）`" :value="c.id" />
          </el-select>
          <div v-if="credentials.length === 0" class="faint">还没有凭据，请先到「{{ scope === 'admin' ? '全部凭据' : '我的凭据' }}」页面创建。</div>
        </el-form-item>
        <el-form-item label="仓库 owner" required>
          <el-input v-model="createForm.owner" placeholder="例如 teamcity" />
        </el-form-item>
        <el-form-item label="仓库名 repo" required>
          <el-input v-model="createForm.repo" placeholder="例如 docs" />
        </el-form-item>
        <el-form-item label="分支" required>
          <el-input v-model="createForm.branch" placeholder="master（支持 feature/x 多级分支）" />
        </el-form-item>
        <el-form-item>
          <el-checkbox v-model="createForm.registerHook">保存后立即在平台幂等注册 Webhook</el-checkbox>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="createOpen = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="submitCreate">保存</el-button>
      </template>
    </el-dialog>

    <!-- Edit dialog -->
    <el-dialog v-model="editOpen" title="编辑仓库绑定" width="480px">
      <el-form label-position="top" @submit.prevent>
        <el-form-item label="平台凭据">
          <el-select v-model="editForm.credentialId" style="width: 100%">
            <el-option v-for="c in credentials" :key="c.id" :label="`${c.name}（${c.platform}）`" :value="c.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="分支">
          <el-input v-model="editForm.branch" />
        </el-form-item>
        <el-form-item>
          <el-checkbox v-model="editForm.enabled">启用该仓库绑定（禁用后 Webhook 不会入队）</el-checkbox>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="editOpen = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="submitEdit">保存</el-button>
      </template>
    </el-dialog>

    <!-- Unlink dialog -->
    <el-dialog v-model="unlinkOpen" title="解绑仓库" width="460px">
      <p>确认解绑 <span class="mono-text">{{ unlinkTarget?.owner }}/{{ unlinkTarget?.repo }}@{{ unlinkTarget?.branch }}</span>？</p>
      <p class="faint">解绑会删除本地绑定与关联部署任务记录，已部署的静态内容仍保留在 projects 目录中。</p>
      <el-checkbox v-model="unlinkDeleteHook" :disabled="!unlinkTarget?.webhookId">同时删除平台侧的 Webhook</el-checkbox>
      <template #footer>
        <el-button @click="unlinkOpen = false">取消</el-button>
        <el-button type="danger" :loading="saving" @click="submitUnlink">确认解绑</el-button>
      </template>
    </el-dialog>

    <!-- Config dialog -->
    <el-dialog v-model="configOpen" title="gitage.config.json（只读）" width="640px">
      <div v-if="configLoading" class="loading-block">加载中…</div>
      <template v-else>
        <p class="hint">来源：{{ configSourceLabel }}。该文件在仓库根目录维护，控制台不提供在线编辑。</p>
        <pre class="config-pre">{{ configRaw || '（未找到配置文件，将使用默认配置）' }}</pre>
      </template>
      <template #footer>
        <el-button @click="configOpen = false">关闭</el-button>
      </template>
    </el-dialog>

    <!-- One-time secret dialog -->
    <el-dialog v-model="secretOpen" title="Webhook Secret" width="560px">
      <div class="secret-once">
        <strong>请立即保存该 Secret。</strong>它只在本次响应中显示一次，平台 Hook 已自动写入该 Secret；若丢失可再次点击「更新 Hook」重新生成。
        <div style="margin-top: 8px"><code>{{ secretValue }}</code></div>
      </div>
      <p class="faint">回调地址：{{ secretHookUrl }}</p>
      <template #footer>
        <el-button type="primary" @click="secretOpen = false">我已保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import type { Binding, Credential } from '@/types'
import type { Scope } from '@/api'
import {
  createBinding,
  deleteBinding,
  deleteHook,
  deployBinding,
  getBindingConfig,
  listBindings,
  listCredentials,
  registerHook,
  updateBinding,
} from '@/api'
import { errorMessage } from '@/api/client'
import EmptyState from '@/components/EmptyState.vue'

const props = defineProps<{ scope: Scope }>()

const items = ref<Binding[]>([])
const credentials = ref<Credential[]>([])
const loading = ref(true)
const error = ref('')
const saving = ref(false)
const busyId = ref('')

const createOpen = ref(false)
const createForm = reactive({ credentialId: '', owner: '', repo: '', branch: 'master', registerHook: true })

const editOpen = ref(false)
const editId = ref('')
const editForm = reactive({ credentialId: '', branch: '', enabled: true })

const unlinkOpen = ref(false)
const unlinkTarget = ref<Binding | null>(null)
const unlinkDeleteHook = ref(false)

const configOpen = ref(false)
const configLoading = ref(false)
const configRaw = ref('')
const configSource = ref('')

const secretOpen = ref(false)
const secretValue = ref('')
const secretHookUrl = ref('')

const configSourceLabel = computed(() => {
  switch (configSource.value) {
    case 'deployed':
      return '已部署分支目录'
    case 'platform':
      return 'Git 平台 API（当前分支）'
    case 'default':
      return '默认配置'
    default:
      return configSource.value || '—'
  }
})

async function load() {
  loading.value = true
  error.value = ''
  try {
    const [b, c] = await Promise.all([listBindings(props.scope), listCredentials(props.scope)])
    items.value = b.items
    credentials.value = c.items
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

function openCreate() {
  createForm.credentialId = credentials.value[0]?.id || ''
  createForm.owner = ''
  createForm.repo = ''
  createForm.branch = 'master'
  createForm.registerHook = true
  createOpen.value = true
}

function showSecret(binding: Binding) {
  if (binding.webhookSecret) {
    secretValue.value = binding.webhookSecret
    secretHookUrl.value = binding.hookUrl
    secretOpen.value = true
  }
}

async function submitCreate() {
  if (!createForm.credentialId || !createForm.owner.trim() || !createForm.repo.trim() || !createForm.branch.trim()) {
    ElMessage.warning('请填写完整的凭据、owner、repo 与分支')
    return
  }
  saving.value = true
  try {
    const res = await createBinding(props.scope, {
      credentialId: createForm.credentialId,
      owner: createForm.owner.trim(),
      repo: createForm.repo.trim(),
      branch: createForm.branch.trim(),
      registerHook: createForm.registerHook,
    })
    createOpen.value = false
    if (res.webhookSecret) {
      showSecret(res)
      ElMessage.success('仓库绑定已创建，Hook 已注册')
    } else {
      ElMessage.success('仓库绑定已创建')
    }
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
    await load()
  } finally {
    saving.value = false
  }
}

function openEdit(row: Binding) {
  editId.value = row.id
  editForm.credentialId = row.credentialId
  editForm.branch = row.branch
  editForm.enabled = row.enabled
  editOpen.value = true
}

async function submitEdit() {
  saving.value = true
  try {
    await updateBinding(props.scope, editId.value, {
      credentialId: editForm.credentialId,
      branch: editForm.branch.trim(),
      enabled: editForm.enabled,
    })
    editOpen.value = false
    ElMessage.success('仓库绑定已更新')
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    saving.value = false
  }
}

async function onRegisterHook(row: Binding) {
  busyId.value = row.id
  try {
    const res = await registerHook(props.scope, row.id)
    showSecret(res)
    ElMessage.success(row.webhookId ? 'Hook 已更新' : 'Hook 已注册')
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    busyId.value = ''
  }
}

async function onDeleteHook(row: Binding) {
  try {
    await ElMessageBox.confirm(`确认删除 ${row.owner}/${row.repo} 在平台上的 Webhook？`, '删除 Hook', { type: 'warning', confirmButtonText: '删除' })
  } catch {
    return
  }
  busyId.value = row.id
  try {
    await deleteHook(props.scope, row.id)
    ElMessage.success('平台 Hook 已删除')
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    busyId.value = ''
  }
}

async function onDeploy(row: Binding) {
  try {
    const res = await deployBinding(props.scope, row.id)
    ElMessage.success(`已创建手动部署任务 ${res.task.id.slice(-8)}，可在部署任务页面查看进度`)
  } catch (e) {
    ElMessage.error(errorMessage(e))
  }
}

async function onViewConfig(row: Binding) {
  configOpen.value = true
  configLoading.value = true
  configRaw.value = ''
  configSource.value = ''
  try {
    const res = await getBindingConfig(props.scope, row.id)
    configSource.value = res.source
    if (res.raw) {
      try {
        configRaw.value = JSON.stringify(JSON.parse(res.raw), null, 2)
      } catch {
        configRaw.value = res.raw
      }
    } else {
      configRaw.value = ''
    }
  } catch (e) {
    ElMessage.error(errorMessage(e))
    configOpen.value = false
  } finally {
    configLoading.value = false
  }
}

function openUnlink(row: Binding) {
  unlinkTarget.value = row
  unlinkDeleteHook.value = !!row.webhookId
  unlinkOpen.value = true
}

async function submitUnlink() {
  if (!unlinkTarget.value) return
  saving.value = true
  try {
    await deleteBinding(props.scope, unlinkTarget.value.id, unlinkDeleteHook.value)
    unlinkOpen.value = false
    ElMessage.success('仓库绑定已解绑')
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    saving.value = false
  }
}

onMounted(load)
watch(() => props.scope, load)
</script>

<style scoped>
.config-pre {
  background: var(--code-bg);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  padding: 12px;
  font-family: var(--font-mono);
  font-size: 12.5px;
  line-height: 1.55;
  overflow: auto;
  max-height: 420px;
  margin: 0;
}
</style>
