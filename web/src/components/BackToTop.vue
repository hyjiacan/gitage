<template>
  <Transition name="back-top">
    <button v-if="visible" type="button" class="back-to-top" aria-label="回到顶部" title="回到顶部" @click="scrollTop">
      <span class="arrow" aria-hidden="true">↑</span>
      <span class="label">回到顶部</span>
    </button>
  </Transition>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'

const props = withDefaults(defineProps<{ threshold?: number }>(), { threshold: 400 })

const route = useRoute()
const visible = ref(false)
let mutationObserver: MutationObserver | null = null
let boundScroller: HTMLElement | null = null

// Expanded document/explorer views are fixed overlays that scroll internally;
// prefer their scrollTop so "back to top" works while enlarged.
function activeScroller(): HTMLElement | null {
  if (typeof document === 'undefined') return null
  return document.querySelector<HTMLElement>('.doc-main.expanded, .explorer-page.is-expanded')
}

function syncScroller() {
  const scroller = activeScroller()
  if (scroller === boundScroller) return
  boundScroller?.removeEventListener('scroll', update)
  boundScroller = scroller
  boundScroller?.addEventListener('scroll', update, { passive: true })
}

function currentScrollTop(): number {
  const scroller = activeScroller()
  if (scroller) return scroller.scrollTop
  return window.scrollY
}

function update() {
  syncScroller()
  visible.value = currentScrollTop() > props.threshold
}

function onResize() {
  update()
}

function onCapturedScroll() {
  update()
}

function scrollTop() {
  const reduce = typeof window.matchMedia === 'function' && window.matchMedia('(prefers-reduced-motion: reduce)').matches
  const behavior: ScrollBehavior = reduce ? 'auto' : 'smooth'
  const scroller = activeScroller()
  if (scroller) {
    scroller.scrollTo({ top: 0, behavior })
    return
  }
  window.scrollTo({ top: 0, behavior })
}

onMounted(() => {
  window.addEventListener('scroll', update, { passive: true })
  // Capture scroll events emitted by inner scroll containers (e.g. expanded views).
  document.addEventListener('scroll', onCapturedScroll, { capture: true, passive: true })
  window.addEventListener('resize', onResize)
  if (typeof MutationObserver !== 'undefined') {
    mutationObserver = new MutationObserver(() => update())
    mutationObserver.observe(document.body, { attributes: true, attributeFilter: ['class'], subtree: true })
  }
  update()
})

onBeforeUnmount(() => {
  window.removeEventListener('scroll', update)
  document.removeEventListener('scroll', onCapturedScroll, { capture: true })
  window.removeEventListener('resize', onResize)
  boundScroller?.removeEventListener('scroll', update)
  boundScroller = null
  mutationObserver?.disconnect()
  mutationObserver = null
})

watch(
  () => route.fullPath,
  () => {
    visible.value = false
    window.setTimeout(update, 0)
  },
)
</script>

<style scoped>
.back-to-top {
  position: fixed;
  right: 24px;
  bottom: 24px;
  /* Above expanded overlays (.doc-main.expanded / .explorer-page.is-expanded use z-index: 100). */
  z-index: 120;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 8px 12px;
  border: 1px solid var(--border-strong);
  border-radius: 999px;
  background: var(--surface);
  color: var(--text);
  font: inherit;
  font-size: 13px;
  line-height: 1.4;
  cursor: pointer;
  box-shadow: 0 4px 14px rgba(24, 24, 27, 0.12);
}
.back-to-top:hover {
  border-color: var(--primary);
  color: var(--primary);
}
.arrow {
  font-size: 14px;
  line-height: 1;
}
.back-top-enter-active,
.back-top-leave-active {
  transition: opacity 0.15s ease, transform 0.15s ease;
}
.back-top-enter-from,
.back-top-leave-to {
  opacity: 0;
  transform: translateY(6px);
}
@media (max-width: 767px) {
  .back-to-top {
    right: 14px;
    bottom: 16px;
    min-height: 44px;
    padding: 10px 14px;
  }
}
</style>
