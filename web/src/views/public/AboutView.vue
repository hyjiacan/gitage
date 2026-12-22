<template>
  <div class="page-container about">
    <h1 class="page-title">关于 {{ meta?.name || 'Gitage' }}</h1>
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
          <dd><span>{{ fileInfoModeLabel }}</span></dd>
          <dt>Office 在线预览</dt>
          <dd>{{ meta?.kkFileViewUrl ? '已配置 kkFileView' : '未配置（Office 文件提供下载）' }}</dd>
        </dl>
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import type { MetaInfo } from '@/types'
import { getMeta } from '@/api'

const meta = ref<MetaInfo | null>(null)
const fileInfoModeLabel = computed(() => {
  const mode = meta.value?.fileInfoMode
  if (mode === 'off') return '关闭（不显示文件提交元信息）'
  if (mode === 'lazy') return '按需读取（首次访问时查询）'
  if (mode === 'indexed') return '预索引（后台提前建立索引）'
  return '未知'
})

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
  font-size: 13px;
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
