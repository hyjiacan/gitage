import { ref } from 'vue'

const configuredTimeZone = ref('')
const nowTick = ref(Date.now())
let ticker: number | null = null

function ensureTicker() {
  if (ticker !== null || typeof window === 'undefined') return
  ticker = window.setInterval(() => {
    nowTick.value = Date.now()
  }, 30000)
}

/** Reactive current timestamp used by relative time helpers so labels stay fresh. */
export function currentTime(): number {
  ensureTicker()
  return nowTick.value || Date.now()
}

/** Sets the site-wide IANA timezone used for absolute time formatting ("" = browser local). */
export function setConfiguredTimeZone(tz: string) {
  const next = (tz || '').trim()
  if (next === configuredTimeZone.value) return
  if (next) {
    try {
      new Intl.DateTimeFormat('zh-CN', { timeZone: next })
    } catch {
      configuredTimeZone.value = ''
      return
    }
  }
  configuredTimeZone.value = next
}

export function getConfiguredTimeZone(): string {
  return configuredTimeZone.value
}

export function parseDate(value?: string | null): Date | null {
  if (!value) return null
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return null
  return d
}

interface DateParts {
  year: string
  month: string
  day: string
  hour: string
  minute: string
  second: string
}

function dateParts(d: Date): DateParts {
  const tz = configuredTimeZone.value
  if (tz) {
    try {
      const fmt = new Intl.DateTimeFormat('en-CA', {
        timeZone: tz,
        year: 'numeric',
        month: '2-digit',
        day: '2-digit',
        hour: '2-digit',
        minute: '2-digit',
        second: '2-digit',
        hourCycle: 'h23',
      })
      const parts = fmt.formatToParts(d)
      const get = (type: string) => parts.find((p) => p.type === type)?.value || '00'
      return {
        year: get('year'),
        month: get('month'),
        day: get('day'),
        hour: get('hour') === '24' ? '00' : get('hour'),
        minute: get('minute'),
        second: get('second'),
      }
    } catch {
      // fall through to browser local
    }
  }
  const pad = (n: number) => String(n).padStart(2, '0')
  return {
    year: String(d.getFullYear()),
    month: pad(d.getMonth() + 1),
    day: pad(d.getDate()),
    hour: pad(d.getHours()),
    minute: pad(d.getMinutes()),
    second: pad(d.getSeconds()),
  }
}

export function relativeTime(value?: string | null): string {
  const d = parseDate(value)
  if (!d) return '—'
  const now = currentTime()
  const diff = Math.max(0, now - d.getTime())
  const sec = Math.floor(diff / 1000)
  if (sec < 60) return '刚刚'
  const min = Math.floor(sec / 60)
  if (min < 60) return `${min} 分钟前`
  const hour = Math.floor(min / 60)
  if (hour < 24) return `${hour} 小时前`
  const day = Math.floor(hour / 24)
  if (day < 30) return `${day} 天前`
  return formatDate(d)
}

export function formatDate(d: Date): string {
  const p = dateParts(d)
  return `${p.year}-${p.month}-${p.day}`
}

export function absoluteTime(value?: string | null): string {
  const d = parseDate(value)
  if (!d) return ''
  const p = dateParts(d)
  return `${p.year}-${p.month}-${p.day} ${p.hour}:${p.minute}:${p.second}`
}

export function isWithinHours(value: string | undefined | null, hours: number): boolean {
  const d = parseDate(value)
  if (!d) return false
  const now = currentTime()
  return now - d.getTime() <= hours * 3600 * 1000 && d.getTime() <= now + 5 * 60 * 1000
}

export type UpdateLevel = '24h' | '7d' | null

export function updateLevel(value: string | undefined | null): UpdateLevel {
  if (isWithinHours(value, 24)) return '24h'
  if (isWithinHours(value, 24 * 7)) return '7d'
  return null
}

export function formatSize(bytes: number): string {
  if (bytes === null || bytes === undefined || Number.isNaN(bytes) || bytes < 0) return '—'
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  if (bytes < 1024 * 1024 * 1024) return `${(bytes / 1024 / 1024).toFixed(1)} MB`
  return `${(bytes / 1024 / 1024 / 1024).toFixed(2)} GB`
}

export function prefersReducedMotion(): boolean {
  return typeof window !== 'undefined' && typeof window.matchMedia === 'function' && window.matchMedia('(prefers-reduced-motion: reduce)').matches
}

export function scrollBehaviorSmooth(): ScrollBehavior {
  return prefersReducedMotion() ? 'auto' : 'smooth'
}
