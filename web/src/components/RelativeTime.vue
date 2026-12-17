<template>
  <time v-if="date" :datetime="date" :title="absolute" class="rel-time">{{ relative }}</time>
  <span v-else class="rel-time faint">—</span>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { absoluteTime, relativeTime } from '@/utils/time'

const props = defineProps<{ date?: string | null }>()
const relative = computed(() => relativeTime(props.date))
const absolute = computed(() => absoluteTime(props.date))
</script>

<style scoped>
.rel-time {
  white-space: nowrap;
  font-size: 12.5px;
  color: var(--text-muted);
  cursor: default;
}
</style>
