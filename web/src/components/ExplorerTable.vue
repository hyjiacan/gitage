<template>
  <div class="explorer">
    <div class="toolbar">
      <div class="seg" role="group" aria-label="排序方式">
        <button type="button" :class="{ active: sortKey === 'name' }" :aria-pressed="sortKey === 'name'" @click="sortKey = 'name'">按名称</button>
        <button
          type="button"
          :class="{ active: sortKey === 'updated' }"
          :aria-pressed="sortKey === 'updated'"
          :disabled="!metaReady"
          :title="metaReady ? '' : metaUnavailableText"
          @click="sortKey = 'updated'"
        >
          按更新时间
        </button>
      </div>
      <button type="button" class="sort-dir" :aria-label="sortDir === 'asc' ? '切换为降序' : '切换为升序'" @click="sortDir = sortDir === 'asc' ? 'desc' : 'asc'">
        {{ sortDir === 'asc' ? '↑ 升序' : '↓ 降序' }}
      </button>
      <select v-model="timeFilter" class="filter-select" aria-label="按更新时间筛选" :disabled="!metaReady" :title="metaReady ? '' : metaUnavailableText">
        <option value="all">全部时间</option>
        <option value="24h">24 小时内有更新</option>
        <option value="7d">7 天内有更新</option>
      </select>
      <span v-if="metaNotice" class="meta-notice faint" :class="{ error: metaState === 'error' }" role="status">
        {{ metaNotice }}
        <button v-if="metaState === 'error'" type="button" class="retry-link" @click="$emit('meta-retry')">重试</button>
      </span>
      <span class="spacer"></span>
      <span class="faint">共 {{ displayItems.length }} 项</span>
      <div class="seg" role="group" aria-label="视图模式">
        <button type="button" :class="{ active: viewMode === 'list' }" :aria-pressed="viewMode === 'list'" @click="viewMode = 'list'">列表</button>
        <button type="button" :class="{ active: viewMode === 'grid' }" :aria-pressed="viewMode === 'grid'" @click="viewMode = 'grid'">网格</button>
      </div>
    </div>

    <div v-if="loading" class="loading-block">正在加载目录…</div>
    <EmptyState v-else-if="displayItems.length === 0" title="此目录下没有可显示的文件" :description="items.length ? '当前筛选条件下没有匹配项，可以调整筛选条件。' : '目录为空。'" />

    <div v-else-if="viewMode === 'list'" class="table-wrap">
      <table class="explorer-table">
        <thead>
          <tr>
            <th scope="col">名称</th>
            <th scope="col">大小</th>
            <th scope="col">最后修改</th>
            <th scope="col">提交信息</th>
            <th scope="col">操作</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="item in displayItems" :key="item.path" :class="{ recent: isRecent(item) }">
            <td>
              <button type="button" class="name-btn" :class="{ dir: item.type === 'dir' }" :title="item.name" @click="$emit('open', item)">
                <span class="file-icon" aria-hidden="true">{{ item.type === 'dir' ? 'DIR' : fileBadge(item) }}</span>
                <span class="name-text" :title="item.name">{{ item.name }}</span>
              </button>
            </td>
            <td class="mono-text muted">{{ item.type === 'dir' ? '—' : formatSize(item.size) }}</td>
            <td>
              <template v-if="item.type === 'file' && item.meta && item.meta.date">
                <div class="time-cell">
                  <RelativeTime :date="item.meta.date" />
                  <UpdateBadge :date="item.meta.date" />
                </div>
              </template>
              <span v-else-if="item.type === 'file' && metaState === 'loading'" class="faint">加载中…</span>
              <span v-else class="faint">—</span>
            </td>
            <td class="msg-cell" :title="item.meta?.message || ''">
              <span v-if="item.meta && item.meta.message" class="msg-text">{{ item.meta.message }}</span>
              <span v-else-if="item.type === 'file' && metaState === 'loading'" class="faint">加载中…</span>
              <span v-else-if="item.type === 'file'" class="faint">—</span>
            </td>
            <td class="actions-cell">
              <button v-if="item.type === 'file' && allowDownload" type="button" class="link-btn" @click="$emit('download', item)">下载</button>
              <button type="button" class="link-btn" @click="$emit('open', item)">{{ item.type === 'dir' ? '进入' : '打开' }}</button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <div v-else class="grid-view">
      <div v-for="item in displayItems" :key="item.path" class="grid-card" :class="{ recent: isRecent(item) }">
        <button type="button" class="grid-main" @click="$emit('open', item)">
          <span class="grid-badge" :class="item.type" aria-hidden="true">{{ item.type === 'dir' ? 'DIR' : fileBadge(item) }}</span>
          <span class="grid-name" :title="item.name">{{ item.name }}</span>
        </button>
        <div class="grid-meta">
          <template v-if="item.type === 'file' && item.meta && item.meta.date">
            <RelativeTime :date="item.meta.date" />
            <UpdateBadge :date="item.meta.date" />
          </template>
          <span v-else-if="item.type === 'file' && metaState === 'loading'" class="faint">加载中…</span>
          <span v-else class="faint">{{ item.type === 'dir' ? '目录' : formatSize(item.size) }}</span>
        </div>
        <div class="grid-actions">
          <button type="button" class="link-btn" @click="$emit('open', item)">{{ item.type === 'dir' ? '进入' : '打开' }}</button>
          <button v-if="item.type === 'file' && allowDownload" type="button" class="link-btn" @click="$emit('download', item)">下载</button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { TreeNode } from '@/types'
import { formatSize, isWithinHours, parseDate } from '@/utils/time'
import RelativeTime from './RelativeTime.vue'
import UpdateBadge from './UpdateBadge.vue'
import EmptyState from './EmptyState.vue'

export type MetaAvailability = 'off' | 'loading' | 'ready' | 'error'

const props = withDefaults(
  defineProps<{ items: TreeNode[]; loading: boolean; allowDownload?: boolean; metaState?: MetaAvailability }>(),
  {
    allowDownload: false,
    metaState: 'ready',
  },
)
const emit = defineEmits<{
  (e: 'open', node: TreeNode): void
  (e: 'download', node: TreeNode): void
  (e: 'meta-needed', paths: string[]): void
  (e: 'meta-retry'): void
}>()

const sortKey = ref<'name' | 'updated'>('name')
const sortDir = ref<'asc' | 'desc'>('asc')
const timeFilter = ref<'all' | '24h' | '7d'>('all')
const viewMode = ref<'list' | 'grid'>('list')

const metaReady = computed(() => props.metaState === 'ready')
const metaUnavailableText = computed(() => metaNotice.value || '文件元信息不可用')
const metaNotice = computed(() => {
  if (props.metaState === 'loading') return '文件元信息加载中，时间筛选与按更新时间排序暂不可用'
  if (props.metaState === 'error') return '文件元信息加载失败，时间筛选与按更新时间排序暂不可用'
  if (props.metaState === 'off') return '站点未启用文件元信息，时间筛选与按更新时间排序不可用'
  return ''
})

watch(
  () => props.metaState,
  (state) => {
    if (state === 'ready') return
    if (sortKey.value === 'updated') sortKey.value = 'name'
    if (timeFilter.value !== 'all') timeFilter.value = 'all'
  },
)

const displayItems = computed(() => {
  let list = props.items.filter((item) => {
    if (timeFilter.value === 'all' || item.type === 'dir' || !metaReady.value) return true
    const hours = timeFilter.value === '24h' ? 24 : 24 * 7
    return isWithinHours(item.meta?.date, hours)
  })
  list = [...list].sort((a, b) => {
    if (a.type !== b.type) return a.type === 'dir' ? -1 : 1
    let cmp = 0
    if (sortKey.value === 'name' || !metaReady.value) {
      cmp = a.name.toLowerCase().localeCompare(b.name.toLowerCase())
    } else {
      const da = parseDate(a.meta?.date)?.getTime() || 0
      const db = parseDate(b.meta?.date)?.getTime() || 0
      cmp = da - db
      if (cmp === 0) cmp = a.name.toLowerCase().localeCompare(b.name.toLowerCase())
    }
    return sortDir.value === 'asc' ? cmp : -cmp
  })
  return list
})

watch(
  displayItems,
  (list) => {
    if (props.metaState !== 'ready' && props.metaState !== 'loading') return
    const missing = list.filter((i) => i.type === 'file' && !i.meta?.date).map((i) => i.path)
    if (missing.length > 0) emit('meta-needed', missing)
  },
  { immediate: true },
)

function isRecent(item: TreeNode): boolean {
  return metaReady.value && item.type === 'file' && isWithinHours(item.meta?.date, 24)
}

function fileBadge(item: TreeNode): string {
  if (item.isImage || item.isSvg) return 'IMG'
  const ext = (item.ext || '').replace('.', '').toUpperCase()
  if (!ext) return 'FILE'
  return ext.slice(0, 4)
}
</script>

<style scoped>
.seg {
  display: inline-flex;
  border: 1px solid var(--border-strong);
  border-radius: var(--radius-md);
  overflow: hidden;
}
.seg button {
  appearance: none;
  background: var(--surface);
  border: none;
  padding: 5px 10px;
  font: inherit;
  font-size: 12px;
  color: var(--text-muted);
  cursor: pointer;
}
.seg button + button {
  border-left: 1px solid var(--border);
}
.seg button.active {
  background: var(--primary-soft);
  color: var(--primary);
  font-weight: 500;
}
.seg button:hover:not(.active):not(:disabled) {
  background: var(--surface-muted);
}
.seg button:disabled,
.filter-select:disabled {
  opacity: 0.55;
  cursor: not-allowed;
}
.sort-dir,
.filter-select {
  height: 30px;
  border: 1px solid var(--border-strong);
  border-radius: var(--radius-md);
  background: var(--surface);
  color: var(--text);
  font: inherit;
  font-size: 12px;
  padding: 0 8px;
  cursor: pointer;
}
.meta-notice {
  font-size: 12px;
}
.meta-notice.error {
  color: var(--danger);
}
.retry-link {
  appearance: none;
  background: transparent;
  border: 1px solid currentColor;
  border-radius: var(--radius-sm);
  color: inherit;
  font: inherit;
  font-size: 12px;
  padding: 1px 6px;
  margin-left: 4px;
  cursor: pointer;
}
.explorer-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 13px;
}
.explorer-table th {
  text-align: left;
  font-weight: 600;
  font-size: 12px;
  color: var(--text-muted);
  background: var(--surface-muted);
  padding: 8px 12px;
  border-bottom: 1px solid var(--border);
  white-space: nowrap;
}
.explorer-table td {
  padding: 6px 12px;
  border-bottom: 1px solid var(--border);
  vertical-align: middle;
  max-width: 360px;
}
.explorer-table tbody tr:last-child td {
  border-bottom: none;
}
.explorer-table tbody tr.recent {
  background: var(--update-24h-soft);
}
.explorer-table tbody tr:hover {
  background: var(--surface-hover);
}
.explorer-table tbody tr.recent:hover {
  background: var(--update-24h-soft);
}
.name-btn {
  appearance: none;
  background: transparent;
  border: none;
  padding: 0;
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font: inherit;
  color: var(--text);
  cursor: pointer;
  text-align: left;
  max-width: 100%;
  min-width: 0;
}
.name-btn:hover .name-text {
  color: var(--primary);
  text-decoration: underline;
}
.name-btn.dir .name-text {
  font-weight: 500;
}
.file-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 34px;
  height: 20px;
  padding: 0 4px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border);
  background: var(--surface-muted);
  font-family: var(--font-mono);
  font-size: 10px;
  color: var(--text-muted);
  flex: none;
}
.name-btn.dir .file-icon {
  background: var(--primary-soft);
  border-color: var(--primary-border);
  color: var(--primary);
}
.name-text {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.time-cell {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.msg-cell {
  max-width: 320px;
}
.msg-text {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--text-muted);
  font-size: 12px;
}
.actions-cell {
  white-space: nowrap;
}
.link-btn {
  appearance: none;
  background: transparent;
  border: none;
  padding: 4px 6px;
  color: var(--primary);
  font: inherit;
  font-size: 12px;
  cursor: pointer;
  border-radius: var(--radius-sm);
}
.link-btn:hover {
  text-decoration: underline;
  background: var(--surface-muted);
}
.grid-view {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(190px, 1fr));
  gap: 10px;
}
.grid-card {
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  padding: 10px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.grid-card.recent {
  background: var(--update-24h-soft);
  border-color: var(--warning-border);
}
.grid-main {
  appearance: none;
  background: transparent;
  border: none;
  padding: 0;
  width: 100%;
  display: flex;
  align-items: center;
  gap: 8px;
  font: inherit;
  text-align: left;
  cursor: pointer;
  color: var(--text);
  min-width: 0;
}
.grid-badge {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 36px;
  height: 22px;
  border-radius: var(--radius-sm);
  border: 1px solid var(--border);
  background: var(--surface-muted);
  font-family: var(--font-mono);
  font-size: 10px;
  color: var(--text-muted);
  flex: none;
}
.grid-badge.dir {
  background: var(--primary-soft);
  color: var(--primary);
  border-color: var(--primary-border);
}
.grid-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 13px;
}
.grid-meta {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.grid-actions {
  display: flex;
  gap: 4px;
  justify-content: flex-end;
  border-top: 1px solid var(--border);
  padding-top: 4px;
}
@media (max-width: 767px) {
  .explorer-table th,
  .explorer-table td {
    padding: 8px 8px;
  }
  .sort-dir,
  .filter-select,
  .seg button,
  .link-btn,
  .retry-link {
    min-height: 44px;
  }
  .name-btn {
    min-height: 44px;
  }
}
</style>
