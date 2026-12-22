<template>
  <div class="file-preview">
    <!-- Markdown -->
    <MarkdownView
      v-if="previewType === 'markdown' || (previewType === 'text' && markdownLike)"
      :content="file.content || ''"
      :owner="owner"
      :repo="repo"
      :branch-key="branchKey"
      :content-root="contentRoot"
      :current-path="file.path"
      @toc="$emit('toc', $event)"
    />

    <!-- Plain text -->
    <pre v-else-if="previewType === 'text'" class="file-text">{{ file.content }}</pre>

    <!-- Code -->
    <div v-else-if="previewType === 'code'" class="code-view">
      <div class="code-view-header">
        <span class="mono-text code-file-name" :title="file.name">{{ file.name }}</span>
        <span>
          <button type="button" class="copy-btn" @click="copyCode">{{ copied ? '已复制' : '复制代码' }}</button>
        </span>
      </div>
      <pre><code class="hljs" :class="codeLangClass" v-html="highlighted"></code></pre>
    </div>

    <!-- Image / SVG -->
    <div v-else-if="previewType === 'image' || previewType === 'svg'" class="media-wrap">
      <img :src="rawUrl" :alt="file.name" class="preview-image" />
    </div>

    <!-- PDF -->
    <PdfViewer v-else-if="previewType === 'pdf'" :url="rawUrl" :allow-download="allowDownload" />

    <!-- Office via kkFileView -->
    <template v-else-if="previewType === 'office'">
      <div v-if="kkUrl" class="kk-wrap">
        <iframe
          :src="kkUrl"
          class="kk-frame"
          :sandbox="kkSandbox"
          referrerpolicy="no-referrer"
          :title="`${file.name} 在线预览`"
        ></iframe>
      </div>
      <div v-else class="card fallback-card">
        <h3>需要配置 kkFileView 才能在线预览 Office 文档</h3>
        <p class="muted">当前未配置 <code>preview.kkfileview_url</code>，可以下载文件后使用本地 Office 软件打开。</p>
        <a v-if="allowDownload" class="el-button el-button--primary" :href="rawUrl + '?download=1'">下载 {{ file.name }}</a>
        <p v-else class="muted">当前站点已关闭文件下载，请联系管理员开启后再下载。</p>
      </div>
    </template>

    <!-- Download fallback -->
    <div v-else class="card fallback-card">
      <h3 :title="file.name">{{ file.name }}</h3>
      <p class="muted">该文件类型 ({{ file.ext || '未知' }}) 不支持在线预览，请下载后查看。</p>
      <a v-if="allowDownload" class="el-button el-button--primary" :href="rawUrl + '?download=1'">下载文件</a>
      <p v-else class="muted">当前站点已关闭文件下载，请联系管理员开启后再下载。</p>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import type { FileContentResponse, MetaInfo } from '@/types'
import { buildRawUrl } from '@/utils/path'
import { highlightCode, looksLikeMarkdown } from '@/utils/markdown'
import { absoluteRawUrl, buildKkFileViewUrl } from '@/utils/kkfileview'
import MarkdownView from './MarkdownView.vue'
import PdfViewer from './PdfViewer.vue'
import type { TocItem } from '@/utils/markdown'

const props = withDefaults(
  defineProps<{
    file: FileContentResponse
    meta: MetaInfo
    owner: string
    repo: string
    branchKey: string
    contentRoot: string
    allowDownload?: boolean
  }>(),
  { allowDownload: false },
)

defineEmits<{ (e: 'toc', toc: TocItem[]): void }>()

const copied = ref(false)
const previewType = computed(() => props.file.previewType)
const markdownLike = computed(() => looksLikeMarkdown(props.file.content || ''))
const rawUrl = computed(() => props.file.rawUrl || buildRawUrl(props.owner, props.repo, props.branchKey, props.contentRoot, props.file.path))
const kkUrl = computed(() => {
  if (!props.meta.kkFileViewUrl) return ''
  return buildKkFileViewUrl(props.meta.kkFileViewUrl, absoluteRawUrl(rawUrl.value))
})
// kkFileView needs its real origin for its own XHR/localStorage; a sandbox
// without allow-same-origin gives the iframe an opaque origin and breaks
// previews. Grant it only for a cross-origin kk address; same-origin kk is
// served by this site and trusted like the app shell itself.
const kkSandbox = computed<string | undefined>(() => {
  const kk = props.meta.kkFileViewUrl
  try {
    if (kk && new URL(kk, window.location.origin).origin === window.location.origin) {
      return undefined
    }
  } catch {
    // Invalid URL: keep the stricter sandbox.
  }
  return 'allow-scripts allow-same-origin allow-forms allow-popups allow-downloads'
})
const highlighted = computed(() => highlightCode(props.file.content || '', props.file.ext || ''))
const codeLangClass = computed(() => `language-${(props.file.ext || '').replace('.', '')}`)

async function copyCode() {
  try {
    await navigator.clipboard.writeText(props.file.content || '')
    copied.value = true
    setTimeout(() => (copied.value = false), 1500)
  } catch {
    copied.value = false
  }
}
</script>

<style scoped>
.file-preview {
  min-width: 0;
}
.code-file-name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.code-view pre {
  margin: 0;
}
.copy-btn {
  appearance: none;
  background: transparent;
  border: 1px solid var(--border-strong);
  border-radius: var(--radius-sm);
  padding: 1px 8px;
  font-size: 12px;
  color: var(--text-muted);
  cursor: pointer;
}
.copy-btn:hover {
  border-color: var(--primary);
  color: var(--primary);
}
.media-wrap {
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  padding: 16px;
  text-align: center;
  overflow: auto;
}
.preview-image {
  max-width: 100%;
  height: auto;
  display: inline-block;
}
.kk-wrap {
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  overflow: hidden;
  background: var(--surface);
}
.kk-frame {
  width: 100%;
  height: min(80vh, 860px);
  border: 0;
  display: block;
}
.fallback-card {
  max-width: 560px;
}
.fallback-card h3 {
  margin: 0 0 6px;
  font-size: 16px;
  overflow-wrap: anywhere;
}
.fallback-card p {
  margin: 0 0 14px;
}
@media (max-width: 767px) {
  .kk-frame {
    height: 70vh;
  }
}
</style>
