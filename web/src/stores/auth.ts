import { defineStore } from 'pinia'
import type { ProviderInfo, User } from '@/types'
import { getAuthProviders, getMe, loginLdap, loginLocal, logoutApi } from '@/api'

interface AuthState {
  user: User | null
  loaded: boolean
  providers: ProviderInfo[]
  initialized: boolean
}

export const useAuthStore = defineStore('auth', {
  state: (): AuthState => ({
    user: null,
    loaded: false,
    providers: [],
    initialized: true,
  }),
  getters: {
    isAdmin: (state) => state.user?.role === 'admin',
  },
  actions: {
    async fetchMe(force = false) {
      if (this.loaded && !force) return this.user
      try {
        const res = await getMe()
        this.user = res.user
      } catch {
        this.user = null
      } finally {
        this.loaded = true
      }
      return this.user
    },
    async fetchProviders() {
      try {
        const res = await getAuthProviders()
        this.providers = res.providers
        this.initialized = res.initialized
      } catch {
        this.providers = []
      }
    },
    async login(username: string, password: string) {
      const res = await loginLocal(username, password)
      this.user = res.user
      this.loaded = true
      return res.user
    },
    async loginWithLdap(username: string, password: string) {
      const res = await loginLdap(username, password)
      this.user = res.user
      this.loaded = true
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
    },
  },
})
