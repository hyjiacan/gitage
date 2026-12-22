<template>
  <time v-if="date" :datetime="date" :title="absolute" :aria-label="`${relative}，${absolute}`" class="rel-time" tabindex="0" @click.stop="toggle" @keydown.enter.prevent="toggle" @keydown.space.prevent="toggle">
    {{ showAbsolute ? absolute : relative }}
  </time>
  <span v-else class="rel-time faint">—</span>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { absoluteTime, relativeTime } from '@/utils/time'

const props = defineProps<{ date?: string | null }>()
const relative = computed(() => relativeTime(props.date))
const absolute = computed(() => absoluteTime(props.date))
const showAbsolute = ref(false)

function toggle() {
  showAbsolute.value = !showAbsolute.value
}
</script>

<style scoped>
.rel-time {
  white-space: nowrap;
  font-size: 12px;
  color: var(--text-muted);
  cursor: pointer;
  border-radius: var(--radius-sm);
}
.rel-time:focus-visible {
  outline: 2px solid var(--primary);
  outline-offset: 1px;
}
</style>
