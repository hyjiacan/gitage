import { onBeforeUnmount, onMounted, ref } from 'vue'

/** Reactive viewport flag for narrow-screen layout switches (e.g. form label-position). */
export function useNarrowScreen(maxWidth = 767) {
  const isNarrow = ref(typeof window !== 'undefined' ? window.innerWidth <= maxWidth : false)
  const update = () => {
    if (typeof window !== 'undefined') isNarrow.value = window.innerWidth <= maxWidth
  }
  onMounted(() => {
    update()
    window.addEventListener('resize', update)
  })
  onBeforeUnmount(() => {
    if (typeof window !== 'undefined') window.removeEventListener('resize', update)
  })
  return isNarrow
}
