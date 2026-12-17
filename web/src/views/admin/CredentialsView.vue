<template>
  <div>
    <div class="admin-view-head">
      <div>
        <h1 class="page-title">{{ scope === 'admin' ? '全部凭据' : '我的凭据' }}</h1>
        <p class="page-subtitle">
          Git 平台访问凭据（个人访问 Token 或显式账密）。密钥加密存储，接口仅返回脱敏值。
        </p>
      </div>
      <el-button type="primary" @click="openCreate">新增凭据</el-button>
    </div>

    <div v-if="error" class="error-alert">
      <span>{{ error }}</span>
      <el-button size="small" @click="load">重试</el-button>
    </div>

    <div v-if="loading" class="loading-block">正在加载凭据…</div>
    <EmptyState v-else-if="items.length === 0" title="还没有凭据" description="添加一个 Git 平台凭据后，就可以绑定仓库并自动注册 Webhook。">
      <el-button type="primary" @click="openCreate">新增凭据</el-button>
    </EmptyState>
    <div v-else class="table-wrap">
      <el-table :data="items" style="width: 100%">
        <el-table-column prop="name" label="名称" min-width="140" />
        <el-table-column prop="platform" label="平台" width="90" />
        <el-table-column prop="baseUrl" label="平台地址" min-width="200" show-overflow-tooltip />
        <el-table-column label="认证方式" width="110">
          <template #default="{ row }">{{ row.authType === 'basic' ? 'Basic 账密' : 'Token' }}</template>
        </el-table-column>
        <el-table-column prop="username" label="用户名" width="120">
          <template #default="{ row }">{{ row.username || '—' }}</template>
        </el-table-column>
        <el-table-column prop="secretMasked" label="密钥" width="140">
          <template #default="{ row }"><span class="mono-text">{{ row.secretMasked }}</span></template>
        </el-table-column>
        <el-table-column v-if="scope === 'admin'" label="归属" width="120">
          <template #default="{ row }">{{ row.ownerUsername || '系统' }}</template>
        </el-table-column>
        <el-table-column label="操作" width="230" fixed="right">
          <template #default="{ row }">
            <div class="actions-row">
              <el-button size="small" :loading="testingId === row.id" @click="test(row)">测试</el-button>
              <el-button size="small" @click="openEdit(row)">编辑</el-button>
              <el-button size="small" type="danger" link @click="remove(row)">删除</el-button>
            </div>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <el-dialog v-model="dialogOpen" :title="editingId ? '编辑凭据' : '新增凭据'" width="520px">
      <el-form label-position="top" @submit.prevent>
        <el-form-item label="平台" required>
          <el-select v-model="form.platform" style="width: 100%">
            <el-option label="Gitea" value="gitea" />
            <el-option label="Gogs" value="gogs" />
            <el-option label="GitLab" value="gitlab" />
            <el-option label="GitHub" value="github" />
          </el-select>
        </el-form-item>
        <el-form-item label="平台地址" required>
          <el-input v-model="form.baseUrl" placeholder="例如 https://git.example.com" />
          <div class="faint">GitHub 需填写 API 基础地址（如 https://api.github.com 或企业地址 https://host/api/v3）；GitLab 填实例根地址。</div>
        </el-form-item>
        <el-form-item label="名称" required>
          <el-input v-model="form.name" maxlength="64" placeholder="便于识别的名称，如 gitea-prod" />
        </el-form-item>
        <el-form-item label="认证方式" required>
          <el-radio-group v-model="form.authType">
            <el-radio value="token">Token（推荐）</el-radio>
            <el-radio value="basic">Basic 账密（老平台）</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item :label="form.authType === 'basic' ? '用户名' : '用户名（可选）'" :required="form.authType === 'basic'">
          <el-input v-model="form.username" autocomplete="off" placeholder="平台登录用户名" />
        </el-form-item>
        <el-form-item :label="form.authType === 'basic' ? '密码' : '个人访问 Token'" :required="!editingId">
          <el-input v-model="form.secret" type="password" show-password autocomplete="new-password" :placeholder="editingId ? '留空表示不修改现有密钥' : '请输入 Token 或密码'" />
          <div class="faint">密钥仅用于平台 API 调用与 Git 克隆认证，不会以明文返回。</div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogOpen = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="save">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import type { Credential } from '@/types'
import type { Scope } from '@/api'
import { createCredential, deleteCredential, listCredentials, testCredential, updateCredential } from '@/api'
import { errorMessage } from '@/api/client'
import EmptyState from '@/components/EmptyState.vue'

const props = defineProps<{ scope: Scope }>()

const items = ref<Credential[]>([])
const loading = ref(true)
const error = ref('')
const testingId = ref('')

const dialogOpen = ref(false)
const editingId = ref('')
const saving = ref(false)
const form = reactive({
  platform: 'gitea',
  baseUrl: '',
  authType: 'token',
  username: '',
  name: '',
  secret: '',
})

async function load() {
  loading.value = true
  error.value = ''
  try {
    const res = await listCredentials(props.scope)
    items.value = res.items
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

function resetForm() {
  form.platform = 'gitea'
  form.baseUrl = ''
  form.authType = 'token'
  form.username = ''
  form.name = ''
  form.secret = ''
}

function openCreate() {
  editingId.value = ''
  resetForm()
  dialogOpen.value = true
}

function openEdit(row: Credential) {
  editingId.value = row.id
  form.platform = row.platform
  form.baseUrl = row.baseUrl
  form.authType = row.authType
  form.username = row.username
  form.name = row.name
  form.secret = ''
  dialogOpen.value = true
}

async function save() {
  if (!form.baseUrl.trim() || !form.name.trim()) {
    ElMessage.warning('请填写平台地址与名称')
    return
  }
  if (!editingId.value && !form.secret) {
    ElMessage.warning('请填写 Token 或密码')
    return
  }
  if (form.authType === 'basic' && !form.username.trim()) {
    ElMessage.warning('Basic 认证需要填写用户名')
    return
  }
  saving.value = true
  try {
    const payload = {
      platform: form.platform,
      baseUrl: form.baseUrl.trim(),
      authType: form.authType,
      username: form.username.trim(),
      name: form.name.trim(),
      secret: form.secret,
    }
    if (editingId.value) {
      await updateCredential(props.scope, editingId.value, payload)
      ElMessage.success('凭据已更新')
    } else {
      await createCredential(props.scope, payload)
      ElMessage.success('凭据已创建')
    }
    dialogOpen.value = false
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    saving.value = false
  }
}

async function test(row: Credential) {
  testingId.value = row.id
  try {
    const res = await testCredential(props.scope, row.id)
    if (res.ok) {
      ElMessage.success(res.username ? `连接成功（账号 ${res.username}）` : '连接成功')
    } else {
      ElMessage.error(`连接失败：${res.message}`)
    }
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    testingId.value = ''
  }
}

async function remove(row: Credential) {
  try {
    await ElMessageBox.confirm(`确认删除凭据「${row.name}」？仍被仓库绑定时无法删除。`, '删除凭据', { type: 'warning', confirmButtonText: '删除' })
  } catch {
    return
  }
  try {
    await deleteCredential(props.scope, row.id)
    ElMessage.success('凭据已删除')
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  }
}

onMounted(load)
watch(() => props.scope, load)
</script>
