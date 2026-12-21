import { defineStore } from 'pinia'
import type { ProviderInfo, ProviderStatus, RegisterInput, User } from '@/types'
import {
  getAuthProviders,
  getMe,
  loginLdap,
  loginLocal,
  logoutApi,
  registerLocal,
  setupInit,
} from '@/api'

const SESSION_HINT_KEY = 'gitage.session.active'

function setSessionHint(active: boolean) {
  if (typeof localStorage === 'undefined') return
  try {
    if (active) localStorage.setItem(SESSION_HINT_KEY, '1')
    else localStorage.removeItem(SESSION_HINT_KEY)
  } catch {
    // storage may be unavailable (private mode); the guard still works for loaded sessions.
  }
}

export function hasSessionHint(): boolean {
  if (typeof localStorage === 'undefined') return false
  try {
    return localStorage.getItem(SESSION_HINT_KEY) === '1'
  } catch {
    return false
  }
}

export function clearSessionHint() {
  setSessionHint(false)
}

interface AuthState {
  user: User | null
  loaded: boolean
  providers: ProviderInfo[]
  providerStatuses: ProviderStatus[]
  providersLoaded: boolean
  initialized: boolean
  setupRequired: boolean
  registrationEnabled: boolean
}

export const useAuthStore = defineStore('auth', {
  state: (): AuthState => ({
    user: null,
    loaded: false,
    providers: [],
    providerStatuses: [],
    providersLoaded: false,
    initialized: true,
    setupRequired: false,
    registrationEnabled: false,
  }),
  getters: {
    isAdmin: (state) => state.user?.role === 'admin',
    isAuditor: (state) => state.user?.role === 'auditor',
    isStaff: (state) => state.user?.role === 'admin' || state.user?.role === 'auditor',
    canWriteAdmin: (state) => state.user?.role === 'admin',
    canUsePlatform: (state) =>
      !!state.user &&
      state.user.enabled &&
      (state.user.role === 'admin' || (state.user.role === 'user' && !!state.user.trusted)),
  },
  actions: {
    async fetchMe(force = false) {
      if (this.loaded && !force) return this.user
      try {
        const res = await getMe()
        this.user = res.user
        setSessionHint(true)
      } catch {
        this.user = null
        setSessionHint(false)
      } finally {
        this.loaded = true
      }
      return this.user
    },
    async fetchProviders(force = false) {
      if (this.providersLoaded && !force) return
      try {
        const res = await getAuthProviders()
        this.providers = res.providers || []
        this.providerStatuses = res.providerStatuses || []
        this.initialized = !!res.initialized
        this.setupRequired = !!res.setupRequired
        this.registrationEnabled = !!res.registrationEnabled
      } catch {
        this.providers = []
        this.providerStatuses = []
      } finally {
        this.providersLoaded = true
      }
    },
    async login(username: string, password: string) {
      const res = await loginLocal(username, password)
      this.user = res.user
      this.loaded = true
      setSessionHint(true)
      return res.user
    },
    async loginWithLdap(username: string, password: string) {
      const res = await loginLdap(username, password)
      this.user = res.user
      this.loaded = true
      setSessionHint(true)
      return res.user
    },
    async register(data: RegisterInput): Promise<{ user: User; pendingApproval: boolean }> {
      const res = await registerLocal(data)
      if (res.pendingApproval) {
        // Account created but awaiting administrator approval: no session yet.
        return { user: res.user, pendingApproval: true }
      }
      this.user = res.user
      this.loaded = true
      setSessionHint(true)
      return { user: res.user, pendingApproval: false }
    },
    async setup(data: RegisterInput) {
      const res = await setupInit(data)
      this.user = res.user
      this.loaded = true
      this.initialized = true
      this.setupRequired = false
      setSessionHint(true)
      return res.user
    },
    async logout() {
      try {
        await logoutApi()
      } catch {
        // logout is idempotent
      }
      this.user = null
      this.loaded = true
      setSessionHint(false)
    },
  },
})
