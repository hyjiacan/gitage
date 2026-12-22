// Theme handling: light by default, follows the OS preference unless the user
// has stored an explicit choice. The `dark` class on <html> drives the CSS
// token overrides and Element Plus dark css-vars.

export type ThemePreference = 'light' | 'dark' | 'system'

const STORAGE_KEY = 'gitage.theme'
let mediaQuery: MediaQueryList | null = null

function readPreference(): ThemePreference {
  try {
    const v = localStorage.getItem(STORAGE_KEY)
    if (v === 'light' || v === 'dark') return v
  } catch {
    // storage may be unavailable
  }
  return 'system'
}

export function systemPrefersDark(): boolean {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return false
  return window.matchMedia('(prefers-color-scheme: dark)').matches
}

export function currentThemePreference(): ThemePreference {
  return readPreference()
}

export function isDarkTheme(): boolean {
  if (typeof document === 'undefined') return false
  if (document.documentElement.classList.contains('dark')) return true
  return currentThemePreference() === 'system' && systemPrefersDark()
}

function applyTheme() {
  if (typeof document === 'undefined') return
  const pref = readPreference()
  const dark = pref === 'dark' || (pref === 'system' && systemPrefersDark())
  document.documentElement.classList.toggle('dark', dark)
  document.documentElement.style.colorScheme = dark ? 'dark' : 'light'
  if (typeof window !== 'undefined') {
    window.dispatchEvent(new CustomEvent('gitage:theme', { detail: { dark } }))
  }
}

export function setThemePreference(pref: ThemePreference) {
  try {
    if (pref === 'system') localStorage.removeItem(STORAGE_KEY)
    else localStorage.setItem(STORAGE_KEY, pref)
  } catch {
    // ignore storage failures
  }
  applyTheme()
}

export function toggleTheme() {
  setThemePreference(isDarkTheme() ? 'light' : 'dark')
}

export function initTheme() {
  if (typeof window === 'undefined') return
  applyTheme()
  if (!mediaQuery && typeof window.matchMedia === 'function') {
    mediaQuery = window.matchMedia('(prefers-color-scheme: dark)')
    const handler = () => {
      if (readPreference() === 'system') applyTheme()
    }
    if (typeof mediaQuery.addEventListener === 'function') mediaQuery.addEventListener('change', handler)
    else if (typeof (mediaQuery as any).addListener === 'function') (mediaQuery as any).addListener(handler)
  }
}
