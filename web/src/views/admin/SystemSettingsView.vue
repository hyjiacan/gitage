<template>
  <div>
    <div class="admin-view-head">
      <div>
        <h1 class="page-title">系统设置</h1>
        <p class="page-subtitle">运行期可修改站点信息、预览地址与外部身份认证配置；路径等只读展示（来自配置文件与环境变量）。</p>
      </div>
      <el-button :loading="loading" @click="loadAll">刷新</el-button>
    </div>

    <div v-if="error" class="error-alert">
      <span>{{ error }}</span>
      <el-button size="small" @click="loadAll">重试</el-button>
    </div>

    <div v-if="configWarnings.length > 0" class="warning-alert" role="status">
      <span v-for="(w, idx) in configWarnings" :key="idx">{{ w }}</span>
    </div>

    <div v-if="loading && !config" class="loading-block">正在加载系统设置…</div>

    <template v-if="config">
      <div class="admin-section">
        <h2>运行期配置</h2>
        <el-form label-width="150px" style="max-width: 620px" @submit.prevent>
          <el-form-item label="站点名称">
            <el-input v-model="form.siteName" maxlength="100" />
          </el-form-item>
          <el-form-item label="站点描述">
            <el-input v-model="form.siteDescription" maxlength="300" />
          </el-form-item>
          <el-form-item label="kkFileView 地址">
            <el-input v-model="form.kkFileViewUrl" placeholder="http://kkfileview.example.com（留空则 Office 仅下载）" />
          </el-form-item>
          <el-form-item>
            <el-button type="primary" :loading="saving" @click="saveConfig">保存运行期配置</el-button>
            <span class="faint" style="margin-left: 8px">保存后立即生效，并写入数据库 settings 表</span>
          </el-form-item>
        </el-form>
      </div>

      <div class="admin-section">
        <div class="section-head-row">
          <h2>外部身份认证</h2>
          <el-button type="primary" :loading="savingAuth" @click="saveAuthConfig">保存认证配置</el-button>
        </div>
        <p class="hint">密钥类字段为只写：留空表示保持现有值不变；保存后立即生效并重载外部登录提供方。</p>
        <el-form label-width="170px" style="max-width: 720px" @submit.prevent>
          <el-form-item label="本地自助注册">
            <el-switch v-model="authForm.localRegistration" active-text="允许注册" inactive-text="关闭注册" />
            <div class="faint field-hint">对应 auth.local.registration_enabled；关闭后登录页不再显示注册入口。默认关闭。</div>
            <div v-if="authForm.localRegistration" class="field-warning">
              安全提示：开启后任何可访问站点的人都可注册账号；自助注册账号默认不可创建平台凭据、仓库绑定或手动部署，需管理员提升为管理员后才可使用平台功能。
            </div>
          </el-form-item>
        </el-form>

        <el-tabs v-model="authTab">
          <el-tab-pane label="OIDC" name="oidc">
            <el-form label-width="170px" style="max-width: 720px" @submit.prevent>
              <el-form-item label="启用 OIDC">
                <el-switch v-model="authForm.oidcEnabled" />
                <div v-if="oidcStatusText" class="field-hint" :class="{ 'field-error': oidcStatusIsError }">{{ oidcStatusText }}</div>
              </el-form-item>
              <el-form-item label="Issuer URL">
                <el-input v-model="authForm.oidcIssuerUrl" placeholder="https://idp.example.com" />
              </el-form-item>
              <el-form-item label="Client ID">
                <el-input v-model="authForm.oidcClientId" placeholder="OIDC 应用 Client ID" />
              </el-form-item>
              <el-form-item label="Client Secret">
                <el-input
                  v-model="authForm.oidcClientSecret"
                  type="password"
                  show-password
                  autocomplete="new-password"
                  :placeholder="secretPlaceholder(oidcSecretState)"
                />
                <div v-if="oidcSecretState === 'decrypt_failed'" class="field-warning">
                  已加密保存但无法解密（请检查主密钥）。直接留空不会修改；确认修复主密钥后再保存，避免覆盖现有密钥。
                </div>
              </el-form-item>
              <el-form-item label="Scopes">
                <el-input v-model="authForm.oidcScopes" placeholder="openid, profile, email（逗号分隔）" />
              </el-form-item>
              <el-form-item label="允许的邮箱域">
                <el-input v-model="authForm.oidcAllowedDomains" placeholder="example.com, corp.example.com（逗号分隔，留空不限制）" />
              </el-form-item>
            </el-form>
          </el-tab-pane>

          <el-tab-pane label="OAuth2" name="oauth2">
            <el-form label-width="170px" style="max-width: 720px" @submit.prevent>
              <el-form-item label="启用 OAuth2">
                <el-switch v-model="authForm.oauth2Enabled" />
                <div v-if="oauth2StatusText" class="field-hint" :class="{ 'field-error': oauth2StatusIsError }">{{ oauth2StatusText }}</div>
              </el-form-item>
              <el-form-item label="Authorization URL">
                <el-input v-model="authForm.oauth2AuthUrl" placeholder="https://idp.example.com/oauth/authorize" />
              </el-form-item>
              <el-form-item label="Token URL">
                <el-input v-model="authForm.oauth2TokenUrl" placeholder="https://idp.example.com/oauth/token" />
              </el-form-item>
              <el-form-item label="Userinfo URL">
                <el-input v-model="authForm.oauth2UserinfoUrl" placeholder="https://idp.example.com/oauth/userinfo" />
              </el-form-item>
              <el-form-item label="Client ID">
                <el-input v-model="authForm.oauth2ClientId" placeholder="OAuth2 应用 Client ID" />
              </el-form-item>
              <el-form-item label="Client Secret">
                <el-input
                  v-model="authForm.oauth2ClientSecret"
                  type="password"
                  show-password
                  autocomplete="new-password"
                  :placeholder="secretPlaceholder(oauth2SecretState)"
                />
                <div v-if="oauth2SecretState === 'decrypt_failed'" class="field-warning">
                  已加密保存但无法解密（请检查主密钥）。直接留空不会修改；确认修复主密钥后再保存，避免覆盖现有密钥。
                </div>
              </el-form-item>
              <el-form-item label="用户名字段">
                <el-input v-model="authForm.oauth2UsernameField" placeholder="login" />
              </el-form-item>
              <el-form-item label="邮箱字段">
                <el-input v-model="authForm.oauth2EmailField" placeholder="email" />
              </el-form-item>
              <el-form-item label="显示名称字段">
                <el-input v-model="authForm.oauth2DisplayNameField" placeholder="name" />
              </el-form-item>
              <el-form-item label="允许的邮箱域">
                <el-input v-model="authForm.oauth2AllowedDomains" placeholder="example.com, corp.example.com（逗号分隔，留空不限制）" />
              </el-form-item>
            </el-form>
          </el-tab-pane>

          <el-tab-pane label="LDAP" name="ldap">
            <el-form label-width="170px" style="max-width: 720px" @submit.prevent>
              <el-form-item label="启用 LDAP">
                <el-switch v-model="authForm.ldapEnabled" />
                <div v-if="ldapStatusText" class="field-hint" :class="{ 'field-error': ldapStatusIsError }">{{ ldapStatusText }}</div>
              </el-form-item>
              <el-form-item label="LDAP URL">
                <el-input v-model="authForm.ldapUrl" placeholder="ldaps://ldap.example.com:636 或 ldap://ldap.example.com:389（ldap:// 需启用 StartTLS）" />
              </el-form-item>
              <el-form-item label="StartTLS">
                <el-switch v-model="authForm.ldapStartTls" />
              </el-form-item>
              <el-form-item label="Bind DN">
                <el-input v-model="authForm.ldapBindDn" placeholder="cn=readonly,dc=example,dc=com" />
              </el-form-item>
              <el-form-item label="Bind Password">
                <el-input
                  v-model="authForm.ldapBindPassword"
                  type="password"
                  show-password
                  autocomplete="new-password"
                  :placeholder="secretPlaceholder(ldapSecretState)"
                />
                <div v-if="ldapSecretState === 'decrypt_failed'" class="field-warning">
                  已加密保存但无法解密（请检查主密钥）。直接留空不会修改；确认修复主密钥后再保存，避免覆盖现有密钥。
                </div>
              </el-form-item>
              <el-form-item label="Base DN">
                <el-input v-model="authForm.ldapBaseDn" placeholder="ou=users,dc=example,dc=com" />
              </el-form-item>
              <el-form-item label="User Filter">
                <el-input v-model="authForm.ldapUserFilter" placeholder="(uid=%s)" />
              </el-form-item>
              <el-form-item label="显示名称属性">
                <el-input v-model="authForm.ldapDisplayNameAttr" placeholder="displayName" />
              </el-form-item>
              <el-form-item label="邮箱属性">
                <el-input v-model="authForm.ldapEmailAttr" placeholder="mail" />
              </el-form-item>
              <el-form-item label="允许的邮箱域">
                <el-input v-model="authForm.ldapAllowedDomains" placeholder="example.com, corp.example.com（逗号分隔，留空不限制）" />
              </el-form-item>
            </el-form>
          </el-tab-pane>
        </el-tabs>

        <div class="callback-hint">
          <div class="callback-title">回调地址（需在身份提供方登记）</div>
          <div>OIDC：<code>{{ callbackBase }}/api/v1/auth/callback/oidc</code></div>
          <div>OAuth2：<code>{{ callbackBase }}/api/v1/auth/callback/oauth2</code></div>
          <div class="faint">
            基于对外地址（server.publicUrl）{{ config.server?.publicUrl ? '' : '；当前未配置 PUBLIC_URL，暂以浏览器当前地址展示' }}。
          </div>
        </div>
      </div>

      <div class="config-grid">
        <div class="admin-section">
          <h2>站点与服务</h2>
          <table class="kv-table">
            <tr><th>监听地址</th><td class="mono-text">{{ config.server?.host }}:{{ config.server?.port }}</td></tr>
            <tr><th>对外地址 (PUBLIC_URL)</th><td class="mono-text">{{ config.server?.publicUrl || '未配置（Webhook 注册与外部登录回调需要配置）' }}</td></tr>
          </table>
        </div>

        <div class="admin-section">
          <h2>路径（只读）</h2>
          <table class="kv-table">
            <tr>
              <th>projects</th>
              <td class="mono-text">{{ config.paths?.projectRoot }} <span class="badge" :class="config.paths?.writable?.projectRoot ? 'badge-7d' : 'badge-24h'">{{ config.paths?.writable?.projectRoot ? '可写' : '不可写' }}</span></td>
            </tr>
            <tr>
              <th>repos（工作区）</th>
              <td class="mono-text">{{ config.paths?.checkoutRoot }} <span class="badge" :class="config.paths?.writable?.checkoutRoot ? 'badge-7d' : 'badge-24h'">{{ config.paths?.writable?.checkoutRoot ? '可写' : '不可写' }}</span></td>
            </tr>
            <tr><th>logs</th><td class="mono-text">{{ config.paths?.logDir }}</td></tr>
            <tr><th>data</th><td class="mono-text">{{ config.paths?.dataDir }}</td></tr>
            <tr><th>SQLite 数据库</th><td class="mono-text">{{ config.paths?.database }}</td></tr>
          </table>
        </div>

        <div class="admin-section">
          <h2>安全与认证</h2>
          <table class="kv-table">
            <tr>
              <th>主密钥</th>
              <td>
                <span class="badge" :class="config.security?.masterKeyConfigured ? 'badge-7d' : 'badge-24h'">{{ config.security?.masterKeyConfigured ? '已配置' : '未配置' }}</span>
                <span v-if="config.security?.masterKeyId" class="faint mono-text" style="margin-left: 6px">key_id={{ config.security.masterKeyId }}</span>
              </td>
            </tr>
            <tr><th>Cookie Secure</th><td>{{ config.security?.cookieSecure ? '开启' : '关闭' }}</td></tr>
            <tr><th>会话有效期</th><td>{{ config.security?.sessionTtlHours }} 小时</td></tr>
            <tr><th>登录限流</th><td>每 5 分钟 {{ config.security?.loginRateLimit }} 次失败</td></tr>
            <tr><th>本地登录</th><td>{{ config.auth?.local?.enabled ? '启用' : '禁用' }}</td></tr>
            <tr>
              <th>本地注册</th>
              <td>
                <span class="badge" :class="config.auth?.local?.registrationEnabled ? 'badge-7d' : ''" :style="config.auth?.local?.registrationEnabled ? undefined : 'background: var(--surface-muted); color: var(--text-muted)'">
                  {{ config.auth?.local?.registrationEnabled ? '启用' : '禁用' }}
                </span>
              </td>
            </tr>
            <tr><th>OIDC</th><td>{{ config.auth?.oidc?.enabled ? `启用 · ${config.auth.oidc.issuerUrl}` : '未启用' }}</td></tr>
            <tr><th>OAuth2</th><td>{{ config.auth?.oauth2?.enabled ? '启用' : '未启用' }}</td></tr>
            <tr><th>LDAP</th><td>{{ config.auth?.ldap?.enabled ? `启用 · ${config.auth.ldap.url}` : '未启用' }}</td></tr>
          </table>
        </div>

        <div class="admin-section">
          <h2>部署与文件元信息</h2>
          <table class="kv-table">
            <tr><th>部署并发上限</th><td>{{ config.deploy?.maxConcurrent }}</td></tr>
            <tr><th>file_info.mode</th><td class="mono-text">{{ config.fileInfo?.mode }} <span class="faint">（off | lazy | indexed）</span></td></tr>
            <tr><th>首次索引范围</th><td>最近 {{ config.fileInfo?.initialScanDays }} 天 / 最多 {{ config.fileInfo?.initialScanMaxCommits }} 个提交</td></tr>
            <tr><th>日志级别 / 文件</th><td>{{ config.log?.level }} / {{ config.log?.file ? '写入文件' : '仅 stdout' }}</td></tr>
          </table>
        </div>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { adminGetConfig, adminPatchConfig } from '@/api'
import { errorMessage } from '@/api/client'

const config = ref<Record<string, any> | null>(null)
const loading = ref(true)
const saving = ref(false)
const savingAuth = ref(false)
const error = ref('')
const authTab = ref<'oidc' | 'oauth2' | 'ldap'>('oidc')

const form = reactive({ siteName: '', siteDescription: '', kkFileViewUrl: '' })

const authForm = reactive({
  localRegistration: false,
  oidcEnabled: false,
  oidcIssuerUrl: '',
  oidcClientId: '',
  oidcClientSecret: '',
  oidcScopes: '',
  oidcAllowedDomains: '',
  oauth2Enabled: false,
  oauth2AuthUrl: '',
  oauth2TokenUrl: '',
  oauth2UserinfoUrl: '',
  oauth2ClientId: '',
  oauth2ClientSecret: '',
  oauth2UsernameField: '',
  oauth2EmailField: '',
  oauth2DisplayNameField: '',
  oauth2AllowedDomains: '',
  ldapEnabled: false,
  ldapUrl: '',
  ldapStartTls: false,
  ldapBindDn: '',
  ldapBindPassword: '',
  ldapBaseDn: '',
  ldapUserFilter: '',
  ldapDisplayNameAttr: '',
  ldapEmailAttr: '',
  ldapAllowedDomains: '',
})

const oidcSecretState = computed(() => secretStateOf(config.value?.auth?.oidc?.clientSecretState, config.value?.auth?.oidc?.clientSecret))
const oauth2SecretState = computed(() => secretStateOf(config.value?.auth?.oauth2?.clientSecretState, config.value?.auth?.oauth2?.clientSecret))
const ldapSecretState = computed(() => secretStateOf(config.value?.auth?.ldap?.bindPasswordState, config.value?.auth?.ldap?.bindPassword))

const configWarnings = computed<string[]>(() => {
  const w = config.value?.warnings
  return Array.isArray(w) ? w.map((v) => String(v)) : []
})

const oidcStatusIsError = computed(() => config.value?.auth?.oidc?.status === 'error')
const oauth2StatusIsError = computed(() => config.value?.auth?.oauth2?.status === 'error')
const ldapStatusIsError = computed(() => config.value?.auth?.ldap?.status === 'error')
const oidcStatusText = computed(() => providerStatusText(config.value?.auth?.oidc))
const oauth2StatusText = computed(() => providerStatusText(config.value?.auth?.oauth2))
const ldapStatusText = computed(() => providerStatusText(config.value?.auth?.ldap))

function secretStateOf(state: unknown, masked: unknown): 'configured' | 'unset' | 'decrypt_failed' {
  if (state === 'configured' || state === 'unset' || state === 'decrypt_failed') return state
  return masked === '***' ? 'configured' : 'unset'
}

function providerStatusText(p: any): string {
  if (!p || !p.enabled) return ''
  if (p.status === 'ready') return ''
  if (p.status === 'error' || p.error) return '初始化失败：' + (p.error || '提供方不可用，请检查配置')
  if (p.status === 'initializing') return '正在后台初始化，完成前登录入口可能不可用；失败会自动重试。'
  return ''
}

const callbackBase = computed(() => {
  const raw = String(config.value?.server?.publicUrl || '').trim()
  const base = raw || (typeof window !== 'undefined' ? window.location.origin : '')
  return base.replace(/\/+$/, '')
})

function listToText(value: unknown): string {
  if (Array.isArray(value)) return value.map((v) => String(v).trim()).filter(Boolean).join(', ')
  if (typeof value === 'string') return value
  return ''
}

function normalizeList(value: unknown): string[] {
  if (!Array.isArray(value)) return []
  return value.map((v) => String(v).trim()).filter(Boolean)
}

function parseList(text: string): string[] {
  return text
    .split(/[,\s]+/)
    .map((s) => s.trim())
    .filter(Boolean)
}

function secretPlaceholder(state: string): string {
  if (state === 'configured') return '已配置，留空不修改'
  if (state === 'decrypt_failed') return '已加密但无法解密（留空保持原值，请先检查主密钥）'
  return '未配置（留空保持为空）'
}

function applyAuthForm(cfg: Record<string, any>) {
  const a = cfg.auth || {}
  authForm.localRegistration = !!a.local?.registrationEnabled

  authForm.oidcEnabled = !!a.oidc?.enabled
  authForm.oidcIssuerUrl = a.oidc?.issuerUrl || ''
  authForm.oidcClientId = a.oidc?.clientId || ''
  authForm.oidcClientSecret = ''
  authForm.oidcScopes = listToText(a.oidc?.scopes)
  authForm.oidcAllowedDomains = listToText(a.oidc?.allowedEmailDomains)

  authForm.oauth2Enabled = !!a.oauth2?.enabled
  authForm.oauth2AuthUrl = a.oauth2?.authUrl || ''
  authForm.oauth2TokenUrl = a.oauth2?.tokenUrl || ''
  authForm.oauth2UserinfoUrl = a.oauth2?.userinfoUrl || ''
  authForm.oauth2ClientId = a.oauth2?.clientId || ''
  authForm.oauth2ClientSecret = ''
  authForm.oauth2UsernameField = a.oauth2?.usernameField || ''
  authForm.oauth2EmailField = a.oauth2?.emailField || ''
  authForm.oauth2DisplayNameField = a.oauth2?.displayNameField || ''
  authForm.oauth2AllowedDomains = listToText(a.oauth2?.allowedEmailDomains)

  authForm.ldapEnabled = !!a.ldap?.enabled
  authForm.ldapUrl = a.ldap?.url || ''
  authForm.ldapStartTls = !!a.ldap?.startTls
  authForm.ldapBindDn = a.ldap?.bindDn || ''
  authForm.ldapBindPassword = ''
  authForm.ldapBaseDn = a.ldap?.baseDn || ''
  authForm.ldapUserFilter = a.ldap?.userFilter || ''
  authForm.ldapDisplayNameAttr = a.ldap?.displayNameAttr || ''
  authForm.ldapEmailAttr = a.ldap?.emailAttr || ''
  authForm.ldapAllowedDomains = listToText(a.ldap?.allowedEmailDomains)
}

function diffBool(patch: Record<string, unknown>, key: string, value: boolean, original: unknown) {
  if (value !== !!original) patch[key] = value
}

function diffString(patch: Record<string, unknown>, key: string, value: string, original: unknown) {
  const next = value.trim()
  const prev = typeof original === 'string' ? original.trim() : ''
  if (next !== prev) patch[key] = next
}

function diffList(patch: Record<string, unknown>, key: string, value: string, original: unknown) {
  const next = parseList(value)
  const prev = normalizeList(original)
  if (JSON.stringify(next) !== JSON.stringify(prev)) patch[key] = next
}

function diffSecret(patch: Record<string, unknown>, key: string, value: string) {
  const trimmed = value.trim()
  if (trimmed !== '' && trimmed !== '***') patch[key] = value
}

async function loadAll() {
  loading.value = true
  error.value = ''
  try {
    const cfg = await adminGetConfig()
    config.value = cfg
    form.siteName = cfg.site?.name || ''
    form.siteDescription = cfg.site?.description || ''
    form.kkFileViewUrl = cfg.preview?.kkfileviewUrl || ''
    applyAuthForm(cfg)
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

async function saveConfig() {
  saving.value = true
  try {
    const patch: Record<string, unknown> = {}
    if (form.siteName !== (config.value?.site?.name || '')) patch['site.name'] = form.siteName
    if (form.siteDescription !== (config.value?.site?.description || '')) patch['site.description'] = form.siteDescription
    if (form.kkFileViewUrl !== (config.value?.preview?.kkfileviewUrl || '')) patch['preview.kkfileview_url'] = form.kkFileViewUrl
    if (Object.keys(patch).length === 0) {
      ElMessage.info('没有需要保存的修改')
      return
    }
    const cfg = await adminPatchConfig(patch)
    config.value = cfg
    form.siteName = cfg.site?.name || ''
    form.siteDescription = cfg.site?.description || ''
    form.kkFileViewUrl = cfg.preview?.kkfileviewUrl || ''
    ElMessage.success('运行期配置已保存')
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    saving.value = false
  }
}

async function saveAuthConfig() {
  savingAuth.value = true
  try {
    const a = config.value?.auth || {}
    const oidc = a.oidc || {}
    const oauth2 = a.oauth2 || {}
    const ldap = a.ldap || {}
    const patch: Record<string, unknown> = {}

    diffBool(patch, 'auth.local.registration_enabled', authForm.localRegistration, a.local?.registrationEnabled)

    diffBool(patch, 'auth.oidc.enabled', authForm.oidcEnabled, oidc.enabled)
    diffString(patch, 'auth.oidc.issuer_url', authForm.oidcIssuerUrl, oidc.issuerUrl)
    diffString(patch, 'auth.oidc.client_id', authForm.oidcClientId, oidc.clientId)
    diffSecret(patch, 'auth.oidc.client_secret', authForm.oidcClientSecret)
    diffList(patch, 'auth.oidc.scopes', authForm.oidcScopes, oidc.scopes)
    diffList(patch, 'auth.oidc.allowed_email_domains', authForm.oidcAllowedDomains, oidc.allowedEmailDomains)

    diffBool(patch, 'auth.oauth2.enabled', authForm.oauth2Enabled, oauth2.enabled)
    diffString(patch, 'auth.oauth2.auth_url', authForm.oauth2AuthUrl, oauth2.authUrl)
    diffString(patch, 'auth.oauth2.token_url', authForm.oauth2TokenUrl, oauth2.tokenUrl)
    diffString(patch, 'auth.oauth2.userinfo_url', authForm.oauth2UserinfoUrl, oauth2.userinfoUrl)
    diffString(patch, 'auth.oauth2.client_id', authForm.oauth2ClientId, oauth2.clientId)
    diffSecret(patch, 'auth.oauth2.client_secret', authForm.oauth2ClientSecret)
    diffString(patch, 'auth.oauth2.username_field', authForm.oauth2UsernameField, oauth2.usernameField)
    diffString(patch, 'auth.oauth2.email_field', authForm.oauth2EmailField, oauth2.emailField)
    diffString(patch, 'auth.oauth2.display_name_field', authForm.oauth2DisplayNameField, oauth2.displayNameField)
    diffList(patch, 'auth.oauth2.allowed_email_domains', authForm.oauth2AllowedDomains, oauth2.allowedEmailDomains)

    diffBool(patch, 'auth.ldap.enabled', authForm.ldapEnabled, ldap.enabled)
    diffString(patch, 'auth.ldap.url', authForm.ldapUrl, ldap.url)
    diffBool(patch, 'auth.ldap.start_tls', authForm.ldapStartTls, ldap.startTls)
    diffString(patch, 'auth.ldap.bind_dn', authForm.ldapBindDn, ldap.bindDn)
    diffSecret(patch, 'auth.ldap.bind_password', authForm.ldapBindPassword)
    diffString(patch, 'auth.ldap.base_dn', authForm.ldapBaseDn, ldap.baseDn)
    diffString(patch, 'auth.ldap.user_filter', authForm.ldapUserFilter, ldap.userFilter)
    diffString(patch, 'auth.ldap.display_name_attr', authForm.ldapDisplayNameAttr, ldap.displayNameAttr)
    diffString(patch, 'auth.ldap.email_attr', authForm.ldapEmailAttr, ldap.emailAttr)
    diffList(patch, 'auth.ldap.allowed_email_domains', authForm.ldapAllowedDomains, ldap.allowedEmailDomains)

    if (Object.keys(patch).length === 0) {
      ElMessage.info('没有需要保存的认证配置修改')
      return
    }
    if (patch['auth.local.registration_enabled'] === true) {
      try {
        await ElMessageBox.confirm(
          '开启自助注册后，任何可访问站点的人都可以注册账号。自助注册账号默认不可创建平台凭据、仓库绑定或手动部署；仍建议仅在受信内网使用。确认继续开启？',
          '确认开启本地自助注册',
          { type: 'warning', confirmButtonText: '确认开启', cancelButtonText: '取消' },
        )
      } catch {
        return
      }
    }
    const cfg = await adminPatchConfig(patch)
    config.value = cfg
    applyAuthForm(cfg)
    if (configWarnings.value.length > 0) {
      ElMessage.warning('认证配置已保存，请查看页面上的安全提示与提供方状态')
    } else {
      ElMessage.success('认证配置已保存')
    }
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    savingAuth.value = false
  }
}

onMounted(loadAll)
</script>

<style scoped>
.config-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(380px, 1fr));
  gap: 16px;
  margin-bottom: 16px;
}
.config-grid .admin-section {
  margin-bottom: 0;
}
.section-head-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  margin-bottom: 12px;
}
.section-head-row h2 {
  margin: 0;
}
.field-hint {
  width: 100%;
  margin-top: 4px;
  line-height: 1.5;
}
.field-warning {
  width: 100%;
  margin-top: 4px;
  line-height: 1.5;
  font-size: 12.5px;
  color: var(--update-24h);
}
.field-error {
  color: var(--danger);
}
.callback-hint {
  margin-top: 4px;
  padding: 10px 12px;
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  background: var(--surface-muted);
  font-size: 12.5px;
  display: flex;
  flex-direction: column;
  gap: 3px;
  overflow-wrap: anywhere;
}
.callback-title {
  font-weight: 600;
  color: var(--text-muted);
  margin-bottom: 2px;
}
.callback-hint code {
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: var(--radius-sm);
  padding: 1px 4px;
  font-size: 12px;
}
@media (max-width: 767px) {
  .config-grid {
    grid-template-columns: minmax(0, 1fr);
  }
  .section-head-row {
    align-items: flex-start;
  }
}
</style>
