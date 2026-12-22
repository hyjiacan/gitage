<template>
  <div class="empty-state" role="status">
    <component :is="`h${headingLevel}`">{{ title }}</component>
    <p v-if="description">{{ description }}</p>
    <slot />
  </div>
</template>

<script setup lang="ts">
withDefaults(defineProps<{ title: string; description?: string; headingLevel?: 2 | 3 | 4 }>(), {
  headingLevel: 3,
})
</script>
