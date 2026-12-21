<template>
  <div class="file-search">
    <el-input
      v-model="keyword"
      size="small"
      clearable
      placeholder="搜索文件名（含 / 可按路径）"
      aria-label="搜索文件名"
      @keyup.enter="runNow"
    />
    <div v-if="showPanel" class="search-panel" role="region" aria-label="文件搜索结果">
      <div v-if="loading" class="search-state" role="status">搜索中…</div>
      <div v-else-if="error" class="search-state search-error" role="alert">
        <span>{{ error }}</span>
        <button type="button" class="retry-btn" @click="runNow">重试</button>
      </div>
      <div v-else-if="results.length === 0 && searchedQuery" class="search-state">
        未找到匹配“{{ searchedQuery }}”的文件
      </div>
      <template v-else-if="results.length > 0">
        <div class="search-summary faint">
          {{ truncated ? `匹配 ${total} 个，仅显示前 ${results.length} 个` : `找到 ${total} 个文件` }}
        </div>
        <ul class="search-results">
          <li v-for="item in results" :key="item.path">
            <button type="button" class="search-result" :title="item.path" @click="choose(item)">
              <span class="result-name" :title="item.name">{{ item.name }}</span>
              <span class="result-path faint mono-text" :title="item.path">{{ item.path }}</span>
            </button>
          </li>
        </ul>
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import type { SearchItem } from '@/types'
import { searchFiles } from '@/api'
import { errorMessage } from '@/api/client'

const props = defineProps<{ owner: string; repo: string; branchKey: string }>()
const emit = defineEmits<{ (e: 'select', path: string): void }>()

const DEBOUNCE_MS = 250

const keyword = ref('')
const results = ref<SearchItem[]>([])
const total = ref(0)
const truncated = ref(false)
const loading = ref(false)
const error = ref('')
const searchedQuery = ref('')

let timer: number | null = null
let seq = 0

const showPanel = computed(() => keyword.value.trim().length > 0)

function clearTimer() {
  if (timer !== null) {
    window.clearTimeout(timer)
    timer = null
  }
}

function clearResults() {
  seq++
  results.value = []
  total.value = 0
  truncated.value = false
  error.value = ''
  loading.value = false
  searchedQuery.value = ''
}

function resetState() {
  clearTimer()
  if (keyword.value) {
    // Setting keyword triggers the watcher which clears the result states.
    keyword.value = ''
  } else {
    clearResults()
  }
}

async function runSearch(raw: string) {
  const q = raw.trim()
  if (!q) return
  clearTimer()
  const mySeq = ++seq
  loading.value = true
  error.value = ''
  searchedQuery.value = q
  try {
    const res = await searchFiles(props.owner, props.repo, props.branchKey, q, 50)
    if (mySeq !== seq) return
    results.value = res.items || []
    total.value = typeof res.total === 'number' ? res.total : results.value.length
    truncated.value = !!res.truncated
  } catch (e) {
    if (mySeq !== seq) return
    error.value = errorMessage(e)
    results.value = []
    total.value = 0
    truncated.value = false
  } finally {
    if (mySeq === seq) loading.value = false
  }
}

function runNow() {
  const q = keyword.value.trim()
  if (!q) return
  clearTimer()
  runSearch(q)
}

function choose(item: SearchItem) {
  emit('select', item.path)
  resetState()
}

watch(keyword, (val) => {
  clearTimer()
  const q = val.trim()
  if (!q) {
    clearResults()
    return
  }
  seq++
  loading.value = true
  error.value = ''
  results.value = []
  total.value = 0
  truncated.value = false
  searchedQuery.value = ''
  timer = window.setTimeout(() => {
    timer = null
    runSearch(q)
  }, DEBOUNCE_MS)
})

watch(
  () => [props.owner, props.repo, props.branchKey],
  () => resetState(),
)

onBeforeUnmount(() => {
  clearTimer()
  seq++
})

defineExpose({ clear: resetState })
</script>

<style scoped>
.file-search {
  position: relative;
  width: 100%;
  min-width: 0;
}
.search-panel {
  margin-top: 6px;
  max-width: 100%;
  min-width: 0;
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  overflow: hidden;
}
.search-state {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 8px 10px;
  font-size: 12.5px;
  color: var(--text-muted);
}
.search-error {
  color: var(--danger);
  background: var(--danger-soft);
}
.retry-btn {
  appearance: none;
  background: transparent;
  border: 1px solid currentColor;
  border-radius: var(--radius-sm);
  color: inherit;
  font: inherit;
  font-size: 12px;
  padding: 1px 8px;
  cursor: pointer;
  flex: none;
}
.search-summary {
  padding: 6px 10px 4px;
  border-bottom: 1px solid var(--border);
}
.search-results {
  list-style: none;
  margin: 0;
  padding: 2px;
  max-height: 260px;
  overflow: auto;
}
.search-result {
  appearance: none;
  background: transparent;
  border: none;
  width: 100%;
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 1px;
  padding: 5px 8px;
  border-radius: var(--radius-sm);
  text-align: left;
  font: inherit;
  color: var(--text);
  cursor: pointer;
}
.search-result:hover {
  background: var(--surface-muted);
}
.result-name {
  font-size: 13px;
  font-weight: 500;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.result-path {
  font-size: 11.5px;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
@media (max-width: 767px) {
  .search-result {
    padding: 8px;
  }
}
</style>
