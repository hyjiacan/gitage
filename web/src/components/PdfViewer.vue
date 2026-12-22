<template>
  <div class="pdf-viewer">
    <div v-if="error" class="empty-state pdf-error" role="alert">
      <h3>PDF 预览失败</h3>
      <p>{{ error }}</p>
      <div class="pdf-error-actions">
        <a :href="url" target="_blank" rel="noopener">在新窗口打开 PDF</a>
        <a v-if="allowDownload" :href="url + '?download=1'">下载文件</a>
        <button type="button" class="retry-link" @click="retryLoad">重试</button>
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
        <div
          v-if="passwordPromptOpen"
          class="pdf-password"
          role="dialog"
          aria-modal="true"
          aria-labelledby="pdf-password-title"
          aria-describedby="pdf-password-desc"
          @keydown.esc.prevent="cancelPassword"
        >
          <h3 id="pdf-password-title">此 PDF 受密码保护</h3>
          <p id="pdf-password-desc">请输入密码以解锁预览，密码仅保留在当前页面内存中。</p>
          <form class="pdf-password-form" @submit.prevent="submitPassword">
            <label class="pdf-password-label" for="pdf-password-input">PDF 密码</label>
            <input
              id="pdf-password-input"
              ref="passwordInputEl"
              v-model="passwordInput"
              class="pdf-password-input"
              type="password"
              autocomplete="off"
              :aria-invalid="passwordError ? 'true' : 'false'"
              :aria-describedby="passwordError ? 'pdf-password-error' : 'pdf-password-desc'"
              :disabled="loading"
            />
            <div v-if="passwordError" id="pdf-password-error" class="pdf-password-error" role="alert">{{ passwordError }}</div>
            <div class="pdf-password-actions">
              <button type="submit" class="pdf-password-submit" :disabled="loading || !passwordInput">解锁预览</button>
              <button type="button" class="retry-link" @click="cancelPassword">取消</button>
            </div>
          </form>
        </div>
        <div v-else-if="passwordRequired" class="pdf-password-prompt" role="status">
          <p>此 PDF 受密码保护，需要输入密码才能预览。</p>
          <div class="pdf-error-actions">
            <button ref="passwordReopenEl" type="button" class="retry-link" @click="openPasswordPrompt">输入密码</button>
            <a :href="url" target="_blank" rel="noopener">在新窗口打开 PDF</a>
            <a v-if="allowDownload" :href="url + '?download=1'">下载文件</a>
          </div>
        </div>
        <template v-else>
          <div v-if="loading && !renderedOnce" class="loading-block">正在加载 PDF…</div>
          <canvas ref="canvasEl" aria-label="PDF 页面"></canvas>
        </template>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'

const props = withDefaults(defineProps<{ url: string; allowDownload?: boolean }>(), { allowDownload: false })

const canvasEl = ref<HTMLCanvasElement | null>(null)
const passwordInputEl = ref<HTMLInputElement | null>(null)
const passwordReopenEl = ref<HTMLButtonElement | null>(null)
const page = ref(1)
const numPages = ref(0)
const error = ref('')
const loading = ref(true)
const renderedOnce = ref(false)
const passwordPromptOpen = ref(false)
const passwordRequired = ref(false)
const passwordInput = ref('')
const passwordError = ref('')

let pdfDoc: any = null
let renderTask: any = null
let loadingTask: any = null
let pdfjsLib: any = null
// Password kept in memory only (never persisted, logged, or put in the URL).
let pdfPassword = ''

function isPasswordException(e: any): boolean {
  return e?.name === 'PasswordException' || e?.constructor?.name === 'PasswordException'
}

function isIncorrectPassword(e: any): boolean {
  // pdf.js PasswordResponses.INCORRECT_PASSWORD === 2
  return e?.code === 2
}

function destroyLoadingTask() {
  if (!loadingTask) return
  try {
    loadingTask.destroy()
  } catch {
    /* ignore */
  }
  loadingTask = null
}

function destroyPdfDoc() {
  if (!pdfDoc) return
  try {
    pdfDoc.destroy()
  } catch {
    /* ignore */
  }
  pdfDoc = null
}

async function loadPdf(password?: string) {
  loading.value = true
  error.value = ''
  renderedOnce.value = false
  passwordError.value = ''
  destroyLoadingTask()
  destroyPdfDoc()
  try {
    if (!pdfjsLib) {
      // 使用 legacy 构建以兼容较旧浏览器（不依赖 Promise.try 等新 API）
      pdfjsLib = await import('pdfjs-dist/legacy/build/pdf.mjs')
      const workerUrl = (await import('pdfjs-dist/legacy/build/pdf.worker.min.mjs?url')).default
      pdfjsLib.GlobalWorkerOptions.workerSrc = workerUrl
    }
    const params: Record<string, unknown> = { url: props.url }
    if (password) params.password = password
    const task = pdfjsLib.getDocument(params)
    loadingTask = task
    try {
      pdfDoc = await task.promise
    } finally {
      if (loadingTask === task) loadingTask = null
    }
    if (password) pdfPassword = password
    passwordRequired.value = false
    passwordPromptOpen.value = false
    passwordError.value = ''
    passwordInput.value = ''
    numPages.value = pdfDoc.numPages
    page.value = 1
    await nextTick()
    await renderPage()
  } catch (e: any) {
    loading.value = false
    if (isPasswordException(e)) {
      passwordRequired.value = true
      passwordPromptOpen.value = true
      passwordInput.value = ''
      passwordError.value = isIncorrectPassword(e) ? '密码错误，请重新输入' : ''
      loadingTask = null
      await nextTick()
      passwordInputEl.value?.focus()
      return
    }
    error.value = e?.message || '无法加载 PDF 文件'
  }
}

function submitPassword() {
  if (loading.value) return
  const password = passwordInput.value
  if (!password) {
    passwordError.value = '请输入密码'
    passwordInputEl.value?.focus()
    return
  }
  passwordPromptOpen.value = false
  loadPdf(password)
}

function cancelPassword() {
  destroyLoadingTask()
  passwordPromptOpen.value = false
  passwordRequired.value = true
  passwordInput.value = ''
  passwordError.value = ''
  loading.value = false
  nextTick(() => passwordReopenEl.value?.focus())
}

function openPasswordPrompt() {
  passwordInput.value = ''
  passwordError.value = ''
  passwordPromptOpen.value = true
  passwordRequired.value = true
  nextTick(() => passwordInputEl.value?.focus())
}

function retryLoad() {
  loadPdf(pdfPassword || undefined)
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

onMounted(() => loadPdf())
watch(
  () => props.url,
  () => {
    destroyLoadingTask()
    destroyPdfDoc()
    pdfPassword = ''
    passwordInput.value = ''
    passwordError.value = ''
    passwordRequired.value = false
    passwordPromptOpen.value = false
    numPages.value = 0
    page.value = 1
    error.value = ''
    nextTick(() => loadPdf())
  },
)
onBeforeUnmount(() => {
  destroyLoadingTask()
  pdfPassword = ''
  passwordInput.value = ''
  if (renderTask) {
    try {
      renderTask.cancel()
    } catch {
      /* ignore */
    }
  }
  destroyPdfDoc()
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
.pdf-password,
.pdf-password-prompt {
  max-width: 420px;
  margin: 40px auto;
  padding: 20px;
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  background: var(--surface);
  text-align: left;
}
.pdf-password h3 {
  margin: 0 0 8px;
  font-size: 15px;
}
.pdf-password p,
.pdf-password-prompt p {
  margin: 0 0 12px;
  font-size: 13px;
  color: var(--text-muted);
  line-height: 1.5;
}
.pdf-password-prompt {
  text-align: center;
}
.pdf-password-form {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.pdf-password-label {
  font-size: 13px;
  font-weight: 500;
  color: var(--text);
}
.pdf-password-input {
  width: 100%;
  height: 34px;
  padding: 0 10px;
  border: 1px solid var(--border-strong);
  border-radius: var(--radius-sm);
  background: var(--surface);
  color: var(--text);
  font: inherit;
  font-size: 14px;
  box-sizing: border-box;
}
.pdf-password-input:focus-visible {
  outline: 2px solid var(--primary);
  outline-offset: 1px;
  border-color: var(--primary);
}
.pdf-password-error {
  font-size: 12px;
  color: var(--danger);
}
.pdf-password-actions {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-top: 4px;
}
.pdf-password-submit {
  appearance: none;
  border: 1px solid var(--primary);
  border-radius: var(--radius-sm);
  background: var(--primary);
  color: #fff;
  font: inherit;
  font-size: 13px;
  padding: 6px 14px;
  cursor: pointer;
}
.pdf-password-submit:disabled {
  opacity: 0.55;
  cursor: not-allowed;
}
</style>
