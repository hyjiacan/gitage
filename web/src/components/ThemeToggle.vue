<template>
  <button
    type="button"
    class="theme-toggle"
    :class="{ labeled }"
    :aria-label="buttonLabel"
    :title="buttonLabel"
    :aria-pressed="dark"
    @click="onToggle"
  >
    <svg
      v-if="dark"
      class="theme-icon"
      viewBox="0 0 24 24"
      width="16"
      height="16"
      fill="none"
      stroke="currentColor"
      stroke-width="2"
      stroke-linecap="round"
      stroke-linejoin="round"
      aria-hidden="true"
      focusable="false"
    >
      <circle cx="12" cy="12" r="4" />
      <path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M4.93 19.07l1.41-1.41M17.66 6.34l1.41-1.41" />
    </svg>
    <svg
      v-else
      class="theme-icon"
      viewBox="0 0 24 24"
      width="16"
      height="16"
      fill="none"
      stroke="currentColor"
      stroke-width="2"
      stroke-linecap="round"
      stroke-linejoin="round"
      aria-hidden="true"
      focusable="false"
    >
      <path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z" />
    </svg>
    <span v-if="labeled" class="theme-label">{{ dark ? '浅色模式' : '深色模式' }}</span>
  </button>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { isDarkTheme, toggleTheme } from '@/utils/theme'

withDefaults(defineProps<{ labeled?: boolean }>(), { labeled: false })

const dark = ref(isDarkTheme())

const buttonLabel = computed(() => (dark.value ? '切换到浅色主题' : '切换到深色主题'))

function sync() {
  dark.value = isDarkTheme()
}

function onToggle() {
  toggleTheme()
  sync()
}

onMounted(() => {
  sync()
  window.addEventListener('gitage:theme', sync)
})

onBeforeUnmount(() => {
  window.removeEventListener('gitage:theme', sync)
})
</script>

<style scoped>
.theme-toggle {
  appearance: none;
  background: transparent;
  border: 1px solid var(--border-strong);
  border-radius: var(--radius-md);
  color: var(--text);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  width: 30px;
  height: 30px;
  padding: 0;
  cursor: pointer;
  font: inherit;
  font-size: 13px;
  white-space: nowrap;
}
.theme-toggle:hover {
  border-color: var(--primary);
  color: var(--primary);
}
.theme-toggle.labeled {
  width: 100%;
  height: auto;
  min-height: 44px;
  padding: 6px 10px;
  justify-content: center;
}
.theme-icon {
  flex: none;
}
</style>
