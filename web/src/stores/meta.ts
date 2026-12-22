import { defineStore } from 'pinia'
import type { MetaInfo, PasswordPolicy } from '@/types'
import { getMeta } from '@/api'
import { setConfiguredTimeZone } from '@/utils/time'
import { defaultPasswordPolicy } from '@/utils/password'

interface MetaState {
  meta: MetaInfo | null
  loaded: boolean
  loading: boolean
  error: string
}

const defaultMeta: MetaInfo = {
  name: 'Gitage',
  description: '',
  kkFileViewUrl: '',
  enableFileInfo: false,
  fileInfoMode: 'off',
  features: {},
  version: '',
  allowDownload: false,
  allowAnonymous: true,
  maintenanceMode: false,
  maintenanceMessage: '',
  announcement: '',
  timezone: '',
  passwordPolicy: defaultPasswordPolicy,
}

let inflight: Promise<MetaInfo> | null = null

export const useMetaStore = defineStore('meta', {
  state: (): MetaState => ({
    meta: null,
    loaded: false,
    loading: false,
    error: '',
  }),
  getters: {
    info: (state): MetaInfo => state.meta || defaultMeta,
    allowDownload: (state): boolean => !!state.meta?.allowDownload,
    allowAnonymous: (state): boolean => state.meta?.allowAnonymous !== false,
    userFeaturesEnabled: (state): boolean => state.meta?.features?.userFeaturesEnabled !== false,
    announcement: (state): string => state.meta?.announcement || '',
    maintenanceMode: (state): boolean => !!state.meta?.maintenanceMode,
    maintenanceMessage: (state): string => state.meta?.maintenanceMessage || '',
    timezone: (state): string => state.meta?.timezone || '',
    passwordPolicy: (state): PasswordPolicy => state.meta?.passwordPolicy || defaultPasswordPolicy,
    siteName: (state): string => state.meta?.name || 'Gitage',
  },
  actions: {
    async load(force = false): Promise<MetaInfo> {
      if (this.loaded && !force && this.meta) return this.meta
      if (inflight && !force) return inflight
      this.loading = true
      this.error = ''
      inflight = getMeta()
        .then((res) => {
          this.meta = { ...defaultMeta, ...res }
          this.loaded = true
          setConfiguredTimeZone(this.meta.timezone || '')
          return this.meta
        })
        .catch((e) => {
          this.error = e instanceof Error ? e.message : '加载站点信息失败'
          if (!this.meta) this.meta = { ...defaultMeta, features: {} }
          return this.meta as MetaInfo
        })
        .finally(() => {
          this.loading = false
          inflight = null
        })
      return inflight
    },
  },
})
