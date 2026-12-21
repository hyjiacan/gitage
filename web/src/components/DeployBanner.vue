<template>
  <div v-if="status.state !== 'idle'" class="info-banner" role="status" aria-live="polite">
    <span class="badge-dot" aria-hidden="true"></span>
    <span v-if="status.state === 'running'">正在部署新版本<template v-if="progressText">（{{ progressText }}）</template>，页面当前展示上一次成功部署的内容<span v-if="status.task">（任务 {{ shortId }}，开始于 {{ started }}）</span>。</span>
    <span v-else>部署任务已排队<span v-if="status.task">（任务 {{ shortId }}）</span>，当前展示上一次成功版本。</span>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { DeployStatus } from '@/types'
import { relativeTime } from '@/utils/time'
import { deployProgressPercent, deployStageLabel } from '@/utils/deploy'

const props = defineProps<{ status: DeployStatus }>()
const shortId = computed(() => (props.status.task?.id || '').slice(-8))
const started = computed(() => relativeTime(props.status.task?.startedAt || props.status.task?.createdAt))
const progressText = computed(() => {
  const task = props.status.task
  if (!task) return ''
  const parts = [`${deployProgressPercent(task)}%`]
  const stage = deployStageLabel(task.progressStage, task.status)
  if (stage && stage !== '执行中') parts.push(stage)
  if (task.progressDetail) parts.push(task.progressDetail)
  return parts.join(' · ')
})
</script>
