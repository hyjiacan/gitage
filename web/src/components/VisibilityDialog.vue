<template>
  <el-dialog :model-value="modelValue" :title="`仓库可见性 · ${bindingTitle}`" width="min(560px, 94vw)" append-to-body destroy-on-close @update:model-value="emit('update:modelValue', $event)">
    <div v-if="loading" class="loading-block">正在加载可见性配置…</div>
    <div v-else-if="loadError" class="error-alert">
      <span>{{ loadError }}</span>
      <el-button size="small" @click="load">重试</el-button>
    </div>
    <el-form v-else label-position="top" @submit.prevent>
      <el-form-item label="谁可以查看该仓库分支的已发布内容">
        <el-select v-model="visibility" style="width: 100%">
          <el-option label="公开（所有人，含匿名访客）" value="public" />
          <el-option label="任意登录用户" value="logged_in" />
          <el-option label="仅所有者、管理员与指定授权用户" value="restricted" />
          <el-option label="仅管理员" value="admin_only" />
        </el-select>
        <div class="field-hint faint">{{ visibilityHint }}</div>
      </el-form-item>
      <el-form-item v-if="visibility === 'restricted'" label="授权用户（按用户名搜索并多选）">
        <el-select
          v-model="selectedUserIds"
          multiple
          filterable
          remote
          reserve-keyword
          :remote-method="searchUsersRemote"
          :loading="searching"
          placeholder="输入用户名或显示名称搜索"
          style="width: 100%"
          no-data-text="没有匹配的用户"
        >
          <el-option v-for="u in userOptions" :key="u.id" :label="`${u.username}${u.displayName ? `（${u.displayName}）` : ''}`" :value="u.id" />
        </el-select>
        <div class="field-hint faint">未勾选的用户将从授权列表中移除；所有者本人与管理员始终可见。搜索无结果时可回车等待检索完成。</div>
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="emit('update:modelValue', false)">取消</el-button>
      <el-button type="primary" :loading="saving" :disabled="loading || !!loadError" @click="save">保存</el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import type { BindingVisibility, UserOption, Visibility } from '@/types'
import { getBindingVisibility, searchUsers, setBindingVisibility, type Scope } from '@/api'
import { errorMessage } from '@/api/client'

const props = defineProps<{
  modelValue: boolean
  scope: Scope
  bindingId: string
  bindingTitle: string
}>()
const emit = defineEmits<{
  (e: 'update:modelValue', value: boolean): void
  (e: 'saved', view: BindingVisibility): void
}>()

const loading = ref(false)
const loadError = ref('')
const saving = ref(false)
const visibility = ref<Visibility>('public')
const selectedUserIds = ref<string[]>([])
const userOptions = ref<UserOption[]>([])
const searching = ref(false)

const visibilityHint = computed(() => {
  switch (visibility.value) {
    case 'public':
      return '任何人都可以访问（默认，保持兼容）。'
    case 'logged_in':
      return '需要登录后才能访问内容，匿名访客将被拒绝。'
    case 'restricted':
      return '仅仓库所有者、管理员以及下方选中的授权用户可以访问。'
    case 'admin_only':
      return '仅管理员可以访问；所有者与授权用户均不可见。'
    default:
      return ''
  }
})

function mergeOptions(users: UserOption[]) {
  const merged = new Map<string, UserOption>()
  for (const u of userOptions.value) merged.set(u.id, u)
  for (const u of users) merged.set(u.id, u)
  userOptions.value = Array.from(merged.values())
}

async function load() {
  loading.value = true
  loadError.value = ''
  try {
    const view = await getBindingVisibility(props.scope, props.bindingId)
    visibility.value = view.visibility
    mergeOptions(view.users)
    selectedUserIds.value = view.users.map((u) => u.id)
  } catch (e) {
    loadError.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

async function searchUsersRemote(q: string) {
  const keyword = (q || '').trim()
  if (!keyword) return
  searching.value = true
  try {
    const res = await searchUsers(keyword)
    mergeOptions(res.items)
  } catch {
    // keep existing options
  } finally {
    searching.value = false
  }
}

async function save() {
  saving.value = true
  try {
    const payload: { visibility: Visibility; userIds?: string[] } = { visibility: visibility.value }
    if (visibility.value === 'restricted') payload.userIds = selectedUserIds.value
    const view = await setBindingVisibility(props.scope, props.bindingId, payload)
    ElMessage.success('仓库可见性已保存')
    emit('saved', view)
    emit('update:modelValue', false)
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    saving.value = false
  }
}

watch(
  () => props.modelValue,
  (open) => {
    if (open) load()
  },
  { immediate: true },
)
</script>

<style scoped>
.field-hint {
  width: 100%;
  margin-top: 4px;
  line-height: 1.5;
}
</style>
