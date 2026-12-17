<template>
  <ul class="catalog-tree">
    <li v-for="node in items" :key="nodeKey(node)">
      <template v-if="node.type === 'dir'">
        <details class="catalog-dir" open>
          <summary>
            <span class="caret" aria-hidden="true"></span>
            <span class="dir-name">{{ node.name }}</span>
          </summary>
          <CatalogTree :items="node.children || []" :current-path="currentPath" @select="$emit('select', $event)" />
        </details>
      </template>
      <template v-else>
        <button
          type="button"
          class="catalog-file"
          :class="{ active: isActive(node) }"
          :title="fileTitle(node)"
          @click="select(node)"
        >
          <span class="file-name">{{ node.name }}</span>
          <span v-if="node.meta && node.meta.date" class="meta-dot" :class="dotClass(node.meta.date)" :title="metaTitle(node.meta)"></span>
        </button>
      </template>
    </li>
  </ul>
</template>

<script setup lang="ts">
import type { CatalogNode, FileMeta } from '@/types'
import { absoluteTime, relativeTime, updateLevel } from '@/utils/time'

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

function nodeKey(node: CatalogNode): string {
  return `${node.type}:${node.type === 'dir' ? node.name : decodeFile(node.file)}`
}

function isActive(node: CatalogNode): boolean {
  return decodeFile(node.file) === props.currentPath
}

function select(node: CatalogNode) {
  const p = decodeFile(node.file)
  if (p) emit('select', p)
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
  font-size: 13.5px;
}
.catalog-tree .catalog-tree {
  padding-left: 12px;
  margin-left: 5px;
  border-left: 1px solid var(--border);
}
li {
  margin: 1px 0;
}
.catalog-dir > summary {
  list-style: none;
  cursor: pointer;
  display: flex;
  align-items: center;
  gap: 5px;
  padding: 3px 4px;
  border-radius: var(--radius-sm);
  color: var(--text);
  font-weight: 500;
  user-select: none;
}
.catalog-dir > summary::-webkit-details-marker {
  display: none;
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
details[open] > summary .caret {
  transform: rotate(0deg);
}
.catalog-dir > summary:hover {
  background: var(--surface-muted);
}
.catalog-file {
  appearance: none;
  background: transparent;
  border: none;
  width: 100%;
  text-align: left;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  padding: 3px 6px 3px 14px;
  border-radius: var(--radius-sm);
  color: var(--text-muted);
  font: inherit;
  cursor: pointer;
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
</style>
