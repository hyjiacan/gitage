<template>
  <div ref="root" class="markdown-body" v-html="result.html"></div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { renderMarkdown, type MarkdownEnv, type TocItem } from '@/utils/markdown'

const props = defineProps<{
  content: string
  owner: string
  repo: string
  branchKey: string
  contentRoot: string
  currentPath: string
}>()

const emit = defineEmits<{ (e: 'toc', toc: TocItem[]): void }>()

const root = ref<HTMLElement | null>(null)

const env = computed<MarkdownEnv>(() => ({
  owner: props.owner,
  repo: props.repo,
  branchKey: props.branchKey,
  contentRoot: props.contentRoot,
  currentPath: props.currentPath,
}))

const result = computed(() => renderMarkdown(props.content || '', env.value))

watch(
  result,
  (val) => {
    emit('toc', val.toc)
    nextTick(() => renderMermaid())
  },
  { immediate: true },
)

let mermaidPromise: Promise<any> | null = null
function loadMermaid() {
  if (!mermaidPromise) {
    mermaidPromise = import('mermaid').then((mod) => {
      const mermaid = mod.default
      mermaid.initialize({
        startOnLoad: false,
        securityLevel: 'strict',
        theme: 'neutral',
        fontFamily: 'system-ui, "Segoe UI", "Microsoft YaHei", sans-serif',
      })
      return mermaid
    })
  }
  return mermaidPromise
}

async function renderMermaid() {
  if (!root.value) return
  const blocks = Array.from(root.value.querySelectorAll<HTMLElement>('.mermaid-block'))
  if (blocks.length === 0) return
  let mermaid: any
  try {
    mermaid = await loadMermaid()
  } catch {
    return
  }
  let i = 0
  for (const block of blocks) {
    const pre = block.querySelector('pre.mermaid')
    if (!pre) continue
    const code = pre.textContent || ''
    if (!code.trim()) continue
    try {
      const id = `mermaid-${Date.now()}-${i++}`
      const { svg } = await mermaid.render(id, code)
      block.innerHTML = svg
    } catch {
      block.classList.add('mermaid-error')
      const err = document.createElement('div')
      err.className = 'faint'
      err.textContent = '流程图渲染失败，请检查 Mermaid 语法。'
      block.appendChild(err)
    }
  }
}

onMounted(() => {
  emit('toc', result.value.toc)
  nextTick(() => renderMermaid())
})
</script>
