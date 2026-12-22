<template>
  <div ref="rootEl" class="file-search">
    <el-input
      v-model="keyword"
      size="small"
      clearable
      placeholder="搜索文件名（含 / 可按路径）"
      aria-label="搜索文件名"
      role="combobox"
      aria-autocomplete="list"
      :aria-expanded="panelVisible"
      aria-controls="file-search-listbox"
      :aria-activedescendant="activeDescendant"
      @keydown="onKeydown"
      @focus="onFocus"
    />
    <div v-if="panelVisible" id="file-search-listbox" class="search-panel" role="listbox" aria-label="文件搜索结果">
      <div v-if="loading" class="search-state" role="status">搜索中…</div>
      <div v-else-if="error" class="search-state search-error" role="alert">
        <span>{{ error }}</span>
        <button type="button" class="retry-btn" @click="runNow">重试</button>
      </div>
      <div v-else-if="results.length === 0 && searchedQuery" class="search-state" role="status">
        未找到匹配“{{ searchedQuery }}”的文件
      </div>
      <template v-else-if="results.length > 0">
        <div class="search-summary faint">
          {{ truncated ? `匹配 ${total} 个，仅显示前 ${results.length} 个` : `找到 ${total} 个文件` }}
        </div>
        <ul class="search-results">
          <li v-for="(item, idx) in results" :key="item.path" role="presentation">
            <button
              :id="`file-search-option-${idx}`"
              type="button"
              class="search-result"
              :class="{ active: idx === activeIndex }"
              role="option"
              :aria-selected="idx === activeIndex"
              :title="item.path"
              @click="choose(item)"
              @mouseenter="activeIndex = idx"
            >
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
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import type { SearchItem } from '@/types'
import { searchFiles } from '@/api'
import { errorMessage } from '@/api/client'

const props = defineProps<{ owner: string; repo: string; branchKey: string }>()
const emit = defineEmits<{ (e: 'select', path: string): void }>()

const DEBOUNCE_MS = 250

const rootEl = ref<HTMLElement | null>(null)
const keyword = ref('')
const results = ref<SearchItem[]>([])
const total = ref(0)
const truncated = ref(false)
const loading = ref(false)
const error = ref('')
const searchedQuery = ref('')
const panelOpen = ref(false)
const activeIndex = ref(-1)

let timer: number | null = null
let seq = 0

const hasKeyword = computed(() => keyword.value.trim().length > 0)
const panelVisible = computed(() => panelOpen.value && hasKeyword.value)
const activeDescendant = computed(() => (panelVisible.value && activeIndex.value >= 0 ? `file-search-option-${activeIndex.value}` : undefined))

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
  activeIndex.value = -1
}

function resetState() {
  clearTimer()
  panelOpen.value = false
  activeIndex.value = -1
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
    activeIndex.value = results.value.length > 0 ? 0 : -1
    panelOpen.value = true
  } catch (e) {
    if (mySeq !== seq) return
    error.value = errorMessage(e)
    results.value = []
    total.value = 0
    truncated.value = false
    activeIndex.value = -1
  } finally {
    if (mySeq === seq) loading.value = false
  }
}

function runNow() {
  const q = keyword.value.trim()
  if (!q) return
  clearTimer()
  panelOpen.value = true
  runSearch(q)
}

function choose(item: SearchItem) {
  emit('select', item.path)
  resetState()
}

function moveActive(delta: number) {
  if (results.value.length === 0) return
  const len = results.value.length
  activeIndex.value = (activeIndex.value + delta + len) % len
  nextTick(() => {
    const el = document.getElementById(`file-search-option-${activeIndex.value}`)
    el?.scrollIntoView({ block: 'nearest' })
  })
}

function onKeydown(e: KeyboardEvent | Event) {
  const ev = e as KeyboardEvent
  if (ev.key === 'ArrowDown') {
    ev.preventDefault()
    if (!panelVisible.value) {
      panelOpen.value = true
      if (hasKeyword.value && results.value.length === 0 && !loading.value) runNow()
      return
    }
    moveActive(1)
  } else if (ev.key === 'ArrowUp') {
    ev.preventDefault()
    if (panelVisible.value) moveActive(-1)
  } else if (ev.key === 'Enter') {
    if (panelVisible.value && activeIndex.value >= 0 && results.value[activeIndex.value]) {
      ev.preventDefault()
      choose(results.value[activeIndex.value])
    } else {
      runNow()
    }
  } else if (ev.key === 'Escape') {
    if (panelVisible.value) {
      ev.preventDefault()
      panelOpen.value = false
      activeIndex.value = -1
    } else if (keyword.value) {
      ev.preventDefault()
      resetState()
    }
  }
}

function onFocus() {
  if (hasKeyword.value && (results.value.length > 0 || loading.value || error.value)) panelOpen.value = true
}

function onDocumentPointerDown(e: PointerEvent | MouseEvent) {
  if (!rootEl.value || !panelVisible.value) return
  if (rootEl.value.contains(e.target as Node)) return
  panelOpen.value = false
  activeIndex.value = -1
}

watch(keyword, (val) => {
  clearTimer()
  const q = val.trim()
  activeIndex.value = -1
  if (!q) {
    clearResults()
    panelOpen.value = false
    return
  }
  panelOpen.value = true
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

onMounted(() => {
  document.addEventListener('pointerdown', onDocumentPointerDown)
})

onBeforeUnmount(() => {
  document.removeEventListener('pointerdown', onDocumentPointerDown)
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
  box-shadow: 0 4px 14px rgba(24, 24, 27, 0.08);
}
.search-state {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 8px 10px;
  font-size: 12px;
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
  border: 2px solid transparent;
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
.search-result:hover,
.search-result.active {
  background: var(--surface-muted);
  border-color: var(--primary-border);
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
  font-size: 12px;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
@media (max-width: 767px) {
  .search-result {
    padding: 8px;
    min-height: 44px;
  }
  .retry-btn {
    min-height: 44px;
  }
}
</style>
