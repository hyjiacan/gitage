<template>
  <div class="loading-state" role="status" aria-live="polite">
    <span class="sr-only">{{ text }}</span>
    <div v-for="n in rows" :key="n" class="skeleton-row" :style="{ width: rowWidth(n) }" aria-hidden="true"></div>
  </div>
</template>

<script setup lang="ts">
const props = withDefaults(defineProps<{ text?: string; rows?: number; compact?: boolean }>(), {
  text: '正在加载…',
  rows: 4,
  compact: false,
})

function rowWidth(n: number): string {
  const base = props.compact ? 80 : 100
  const widths = [base, base - 12, base - 6, base - 18, base - 8]
  return `${widths[(n - 1) % widths.length]}%`
}
</script>
