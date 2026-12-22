<template>
  <ul class="catalog-tree">
    <li
      v-for="row in visibleRows"
      :key="row.key"
      class="catalog-row"
      :style="{ paddingLeft: `${row.depth * 12}px` }"
    >
      <button
        v-if="row.isDir"
        type="button"
        class="catalog-dir"
        :aria-expanded="isExpanded(row.key)"
        :title="row.node.name"
        @click="toggle(row.key)"
      >
        <span class="caret" aria-hidden="true"></span>
        <span class="dir-name" :title="row.node.name">{{ row.node.name }}</span>
      </button>
      <button
        v-else
        type="button"
        class="catalog-file"
        :class="{ active: isActive(row) }"
        :aria-current="isActive(row) ? 'location' : undefined"
        :title="fileTitle(row.node)"
        @click="select(row)"
      >
        <span class="file-name" :title="row.node.name">{{ row.node.name }}</span>
        <span
          v-if="row.node.meta && row.node.meta.date"
          class="meta-dot"
          :class="dotClass(row.node.meta.date)"
          :title="metaTitle(row.node.meta)"
        ></span>
      </button>
    </li>
  </ul>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { CatalogNode, FileMeta } from '@/types'
import { absoluteTime, relativeTime, updateLevel } from '@/utils/time'

interface FlatNode {
  key: string
  node: CatalogNode
  depth: number
  isDir: boolean
  path: string
}

// Trees larger than this default to collapsed directories (except the current
// file's ancestors) so thousands of nodes do not render thousands of rows.
const AUTO_EXPAND_LIMIT = 300

const props = defineProps<{ items: CatalogNode[]; currentPath: string }>()
const emit = defineEmits<{ (e: 'select', path: string): void }>()

function decodeFile(file?: string): string {
  if (!file) return ''
  try {
    return decodeURIComponent(file)
  } catch {
    return file
  }
}

function flattenNodes(items: CatalogNode[], parentPath = '', depth = 0, out: FlatNode[] = []): FlatNode[] {
  for (const node of items) {
    if (node.type === 'dir') {
      const dirPath = parentPath ? `${parentPath}/${node.name}` : node.name
      out.push({ key: `d:${dirPath}`, node, depth, isDir: true, path: dirPath })
      flattenNodes(node.children || [], dirPath, depth + 1, out)
    } else {
      const filePath = decodeFile(node.file)
      out.push({
        key: `f:${filePath || `${parentPath}/${node.name}`}#${out.length}`,
        node,
        depth,
        isDir: false,
        path: filePath,
      })
    }
  }
  return out
}

const flatNodes = computed(() => flattenNodes(props.items))
const isLargeTree = computed(() => flatNodes.value.length > AUTO_EXPAND_LIMIT)
const expanded = ref<Set<string>>(new Set())

function ancestorKeys(path: string): string[] {
  if (!path) return []
  const keys: string[] = []
  for (const row of flatNodes.value) {
    if (row.isDir && path.startsWith(`${row.path}/`)) keys.push(row.key)
  }
  return keys
}

function resetExpanded() {
  const next = new Set<string>()
  if (!isLargeTree.value) {
    for (const row of flatNodes.value) {
      if (row.isDir) next.add(row.key)
    }
  }
  for (const key of ancestorKeys(props.currentPath)) next.add(key)
  expanded.value = next
}

function expandAncestors(path: string) {
  const keys = ancestorKeys(path)
  if (keys.length === 0) return
  let changed = false
  const next = new Set(expanded.value)
  for (const key of keys) {
    if (!next.has(key)) {
      next.add(key)
      changed = true
    }
  }
  if (changed) expanded.value = next
}

function isExpanded(key: string): boolean {
  return expanded.value.has(key)
}

function toggle(key: string) {
  const next = new Set(expanded.value)
  if (next.has(key)) next.delete(key)
  else next.add(key)
  expanded.value = next
}

const visibleRows = computed(() => {
  const out: FlatNode[] = []
  let hideDeeperThan = -1
  for (const row of flatNodes.value) {
    if (hideDeeperThan >= 0) {
      if (row.depth > hideDeeperThan) continue
      hideDeeperThan = -1
    }
    out.push(row)
    if (row.isDir && !expanded.value.has(row.key)) {
      hideDeeperThan = row.depth
    }
  }
  return out
})

watch(() => props.items, resetExpanded, { immediate: true })
watch(
  () => props.currentPath,
  (path) => expandAncestors(path),
)

function isActive(row: FlatNode): boolean {
  return row.path !== '' && row.path === props.currentPath
}

function select(row: FlatNode) {
  if (row.path) emit('select', row.path)
}

function fileTitle(node: CatalogNode): string {
  const meta = node.meta
  if (meta && meta.date) return `${meta.message || ''}\n更新于 ${relativeTime(meta.date)}（${absoluteTime(meta.date)}）`
  return node.name
}

function metaTitle(meta: FileMeta): string {
  return `${meta.message || ''} · ${meta.user || ''} · ${absoluteTime(meta.date)}`
}

function dotClass(date: string): string {
  const lvl = updateLevel(date)
  if (lvl === '24h') return 'dot-24h'
  if (lvl === '7d') return 'dot-7d'
  return ''
}
</script>

<style scoped>
.catalog-tree {
  list-style: none;
  margin: 0;
  padding-left: 0;
  font-size: 13px;
}
.catalog-row {
  margin: 1px 0;
  content-visibility: auto;
  contain-intrinsic-size: auto 28px;
}
.catalog-dir,
.catalog-file {
  appearance: none;
  background: transparent;
  border: none;
  width: 100%;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 5px;
  padding: 3px 6px;
  border-radius: var(--radius-sm);
  font: inherit;
  text-align: left;
  cursor: pointer;
}
.catalog-dir {
  color: var(--text);
  font-weight: 500;
  user-select: none;
}
.catalog-dir:hover {
  background: var(--surface-muted);
}
.caret {
  display: inline-block;
  width: 0;
  height: 0;
  border-left: 4px solid transparent;
  border-right: 4px solid transparent;
  border-top: 5px solid var(--text-faint);
  transform: rotate(-90deg);
  transition: transform 0.15s;
  flex: none;
}
.catalog-dir[aria-expanded='true'] .caret {
  transform: rotate(0deg);
}
.dir-name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.catalog-file {
  justify-content: space-between;
  gap: 6px;
  color: var(--text-muted);
  border-left: 2px solid transparent;
}
.catalog-file:hover {
  background: var(--surface-muted);
  color: var(--text);
}
.catalog-file.active {
  background: var(--primary-soft);
  color: var(--primary);
  font-weight: 500;
  border-left-color: var(--primary);
}
.file-name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.meta-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--border-strong);
  flex: none;
}
.meta-dot.dot-24h {
  background: var(--update-24h);
}
.meta-dot.dot-7d {
  background: var(--update-7d);
}
@media (max-width: 767px) {
  .catalog-dir,
  .catalog-file {
    min-height: 44px;
    padding: 8px 6px;
  }
}
</style>
