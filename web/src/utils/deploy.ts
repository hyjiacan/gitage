import type { DeployTask } from '@/types'

const STAGE_LABELS: Record<string, string> = {
  queued: '排队中',
  preparing: '准备部署',
  syncing: '同步代码',
  building: '构建发布副本',
  publishing: '发布上线',
  done: '已完成',
  failed: '失败',
}

export function deployStageLabel(stage?: string, status?: string): string {
  if (stage && STAGE_LABELS[stage]) return STAGE_LABELS[stage]
  if (status === 'success') return '已完成'
  if (status === 'failed') return '失败'
  if (status === 'running') return '执行中'
  if (status === 'queued') return '排队中'
  return ''
}

export function deployProgressPercent(task?: DeployTask | null): number {
  if (!task) return 0
  if (task.status === 'success') return 100
  const n = typeof task.progress === 'number' ? task.progress : 0
  return Math.max(0, Math.min(100, Math.round(n)))
}
