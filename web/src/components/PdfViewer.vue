<template>
  <div class="pdf-viewer">
    <div v-if="error" class="empty-state pdf-error" role="alert">
      <h3>PDF 预览失败</h3>
      <p>{{ error }}</p>
      <div class="pdf-error-actions">
        <a :href="url" target="_blank" rel="noopener">在新窗口打开 PDF</a>
        <a v-if="allowDownload" :href="url + '?download=1'">下载文件</a>
        <button type="button" class="retry-link" @click="loadPdf">重试</button>
      </div>
    </div>
    <template v-else>
      <div class="pdf-toolbar">
        <el-button size="small" :disabled="loading || numPages === 0 || page <= 1" @click="goPage(page - 1)">上一页</el-button>
        <span v-if="numPages > 0 && !loading" class="faint">第 {{ page }} / {{ numPages }} 页</span>
        <span v-else-if="loading" class="faint">加载中…</span>
        <el-button size="small" :disabled="loading || numPages === 0 || page >= numPages" @click="goPage(page + 1)">下一页</el-button>
        <span class="spacer"></span>
        <a :href="url" target="_blank" rel="noopener">在新窗口打开</a>
        <a v-if="allowDownload" :href="url + '?download=1'">下载</a>
      </div>
      <div class="pdf-canvas-wrap">
        <div v-if="loading && !renderedOnce" class="loading-block">正在加载 PDF…</div>
        <canvas ref="canvasEl" aria-label="PDF 页面"></canvas>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'

const props = withDefaults(defineProps<{ url: string; allowDownload?: boolean }>(), { allowDownload: false })

const canvasEl = ref<HTMLCanvasElement | null>(null)
const page = ref(1)
const numPages = ref(0)
const error = ref('')
const loading = ref(true)
const renderedOnce = ref(false)

let pdfDoc: any = null
let renderTask: any = null
let pdfjsLib: any = null

async function loadPdf() {
  loading.value = true
  error.value = ''
  renderedOnce.value = false
  try {
    if (!pdfjsLib) {
      // 使用 legacy 构建以兼容较旧浏览器（不依赖 Promise.try 等新 API）
      pdfjsLib = await import('pdfjs-dist/legacy/build/pdf.mjs')
      const workerUrl = (await import('pdfjs-dist/legacy/build/pdf.worker.min.mjs?url')).default
      pdfjsLib.GlobalWorkerOptions.workerSrc = workerUrl
    }
    const loadingTask = pdfjsLib.getDocument({ url: props.url })
    pdfDoc = await loadingTask.promise
    numPages.value = pdfDoc.numPages
    page.value = 1
    await renderPage()
  } catch (e: any) {
    error.value = e?.message || '无法加载 PDF 文件'
    loading.value = false
  }
}

async function renderPage() {
  if (!pdfDoc || !canvasEl.value) return
  if (renderTask) {
    try {
      renderTask.cancel()
    } catch {
      /* ignore */
    }
    renderTask = null
  }
  loading.value = true
  try {
    const pdfPage = await pdfDoc.getPage(page.value)
    const viewport = pdfPage.getViewport({ scale: 1 })
    const containerWidth = Math.max(320, (canvasEl.value.parentElement?.clientWidth || 900) - 2)
    const scale = Math.min(2, containerWidth / viewport.width)
    const scaled = pdfPage.getViewport({ scale })
    const canvas = canvasEl.value
    const ratio = window.devicePixelRatio || 1
    canvas.width = Math.floor(scaled.width * ratio)
    canvas.height = Math.floor(scaled.height * ratio)
    canvas.style.width = `${Math.floor(scaled.width)}px`
    canvas.style.height = `${Math.floor(scaled.height)}px`
    const ctx = canvas.getContext('2d')
    if (!ctx) throw new Error('浏览器不支持 Canvas')
    ctx.setTransform(ratio, 0, 0, ratio, 0, 0)
    renderTask = pdfPage.render({ canvasContext: ctx, viewport: scaled, canvas })
    await renderTask.promise
    renderedOnce.value = true
    loading.value = false
  } catch (e: any) {
    if (e?.name !== 'RenderingCancelledException') {
      error.value = e?.message || '渲染 PDF 页面失败'
    }
    loading.value = false
  }
}

function goPage(p: number) {
  if (p < 1 || p > numPages.value) return
  page.value = p
  renderPage()
}

onMounted(loadPdf)
watch(
  () => props.url,
  () => {
    if (pdfDoc) {
      pdfDoc.destroy()
      pdfDoc = null
    }
    nextTick(loadPdf)
  },
)
onBeforeUnmount(() => {
  if (renderTask) {
    try {
      renderTask.cancel()
    } catch {
      /* ignore */
    }
  }
  if (pdfDoc) pdfDoc.destroy()
})
</script>

<style scoped>
.pdf-viewer {
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  background: var(--surface);
  overflow: hidden;
}
.pdf-toolbar {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 6px 12px;
  flex-wrap: wrap;
  border-bottom: 1px solid var(--border);
  background: var(--surface-muted);
  font-size: 13px;
}
.pdf-toolbar .spacer {
  flex: 1;
}
.pdf-toolbar a {
  white-space: nowrap;
  font-size: 12px;
}
.pdf-canvas-wrap {
  padding: 12px;
  overflow: auto;
  background: var(--surface-muted);
  text-align: center;
  min-height: 320px;
}
.pdf-canvas-wrap canvas {
  max-width: 100%;
  margin: 0 auto;
  display: block;
  background: #fff;
  box-shadow: 0 1px 4px rgba(24, 24, 27, 0.15);
}
.pdf-error-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 10px 16px;
  justify-content: center;
  align-items: center;
}
.retry-link {
  appearance: none;
  background: transparent;
  border: 1px solid currentColor;
  border-radius: var(--radius-sm);
  color: var(--primary);
  font: inherit;
  font-size: 12px;
  padding: 2px 8px;
  cursor: pointer;
}
</style>
