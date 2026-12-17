<template>
  <div class="page-container about">
    <h1 class="page-title">关于 Gitage</h1>
    <p class="page-subtitle">{{ meta?.description || 'Git 驱动的内网静态站点与文档服务' }}</p>

    <div class="about-grid">
      <section class="card">
        <h2 class="section-title">服务信息</h2>
        <dl class="kv">
          <dt>站点名称</dt>
          <dd>{{ meta?.name || 'Gitage' }}</dd>
          <dt>版本</dt>
          <dd class="mono-text">{{ meta?.version || '未知' }}</dd>
          <dt>文件元信息模式</dt>
          <dd><span class="mono-text">{{ meta?.fileInfoMode || '—' }}</span></dd>
          <dt>Office 在线预览</dt>
          <dd>{{ meta?.kkFileViewUrl ? '已配置 kkFileView' : '未配置（Office 文件提供下载）' }}</dd>
        </dl>
      </section>

      <section class="card">
        <h2 class="section-title">技术栈</h2>
        <ul class="plain-list">
          <li>后端：Go + Gin，SQLite（modernc.org/sqlite），系统 git CLI</li>
          <li>前端：Vue 3 + Vite + TypeScript + Pinia + Vue Router + Element Plus</li>
          <li>文档渲染：markdown-it + highlight.js + mermaid；PDF 使用 pdfjs-dist</li>
          <li>Office / Visio / XMind / PPT 等通过外部 kkFileView 预览</li>
        </ul>
      </section>

      <section class="card">
        <h2 class="section-title">兼容路径</h2>
        <dl class="kv">
          <dt><code>/projects/&lt;owner&gt;/&lt;repo&gt;/&lt;branch&gt;/</code></dt>
          <dd>文档与目录浏览页面</dd>
          <dt><code>/raw/&lt;owner&gt;/&lt;repo&gt;/&lt;branch&gt;/*</code></dt>
          <dd>原始文件（支持 <code>?download</code>）</dd>
          <dt><code>POST /hook/</code></dt>
          <dd>Git 平台 Webhook 入口</dd>
          <dt><code>/api/v1/**</code></dt>
          <dd>新版 REST API</dd>
        </dl>
      </section>

      <section class="card">
        <h2 class="section-title">管理入口</h2>
        <p class="muted">凭据、仓库绑定、Hook 与部署任务在管理后台维护。</p>
        <a class="el-button el-button--primary" href="/manage">进入管理</a>
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import type { MetaInfo } from '@/types'
import { getMeta } from '@/api'

const meta = ref<MetaInfo | null>(null)

onMounted(async () => {
  try {
    meta.value = await getMeta()
  } catch {
    meta.value = null
  }
})
</script>

<style scoped>
.about-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(320px, 1fr));
  gap: 16px;
}
.kv {
  display: grid;
  grid-template-columns: 160px 1fr;
  gap: 6px 12px;
  margin: 0;
  font-size: 13.5px;
}
.kv dt {
  color: var(--text-muted);
}
.kv dd {
  margin: 0;
  word-break: break-word;
}
.plain-list {
  margin: 0;
  padding-left: 18px;
  font-size: 13.5px;
  color: var(--text-muted);
}
.plain-list li + li {
  margin-top: 4px;
}
@media (max-width: 767px) {
  .kv {
    grid-template-columns: 1fr;
    gap: 2px;
  }
  .kv dd {
    margin-bottom: 8px;
  }
}
</style>
