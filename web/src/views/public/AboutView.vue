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
  grid-template-columns: minmax(0, 640px);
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
