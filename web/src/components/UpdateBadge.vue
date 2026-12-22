<template>
  <span v-if="level === '24h'" class="badge badge-24h" title="最近 24 小时内有更新"><span class="badge-dot" aria-hidden="true"></span>24 小时内</span>
  <span v-else-if="level === '7d'" class="badge badge-7d" title="最近 7 天内有更新"><span class="badge-dot" aria-hidden="true"></span>7 天内</span>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { updateLevel } from '@/utils/time'

const props = defineProps<{ date?: string | null }>()
const level = computed(() => updateLevel(props.date))
</script>
