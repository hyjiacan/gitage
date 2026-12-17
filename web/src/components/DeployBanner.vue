<template>
  <div v-if="status.state !== 'idle'" class="info-banner" role="status" aria-live="polite">
    <span class="badge-dot" aria-hidden="true"></span>
    <span v-if="status.state === 'running'">正在部署新版本，页面当前展示上一次成功部署的内容<span v-if="status.task">（任务 {{ shortId }}，开始于 {{ started }}）</span>。</span>
    <span v-else>部署任务已排队<span v-if="status.task">（任务 {{ shortId }}）</span>，当前展示上一次成功版本。</span>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { DeployStatus } from '@/types'
import { relativeTime } from '@/utils/time'

const props = defineProps<{ status: DeployStatus }>()
const shortId = computed(() => (props.status.task?.id || '').slice(-8))
const started = computed(() => relativeTime(props.status.task?.startedAt || props.status.task?.createdAt))
</script>
