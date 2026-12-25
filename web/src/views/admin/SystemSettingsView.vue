<template>
  <div>
    <div class="admin-view-head actions-only">
      <el-button :loading="loading" @click="loadAll">刷新</el-button>
    </div>

    <div v-if="error" class="error-alert" role="alert">
      <span>{{ error }}</span>
      <el-button size="small" @click="loadAll">重试</el-button>
    </div>

    <div v-if="configWarnings.length > 0" class="warning-alert" role="status">
      <span v-for="(w, idx) in configWarnings" :key="idx">{{ w }}</span>
    </div>

    <div v-if="hasUnsaved" class="warning-alert unsaved-banner" role="status">
      <span>当前页面有未保存的修改，请保存对应区块或离开前确认放弃。</span>
    </div>

    <div v-if="loading && !config" class="loading-block">正在加载系统设置…</div>

    <div v-if="!auth.canWriteAdmin" class="warning-alert" role="status">
      <span>只读审计员仅可查看系统设置，不能修改配置。</span>
    </div>

    <template v-if="config">
      <div class="admin-section">
        <h2>运行期配置 · 站点与访问</h2>
        <el-form :disabled="readonly" :label-position="formLabelPosition" :label-width="isNarrow ? 'auto' : '180px'" style="max-width: 760px" @submit.prevent>
          <el-form-item label="站点名称">
            <el-input v-model="form.siteName" maxlength="100" />
          </el-form-item>
          <el-form-item label="站点描述">
            <el-input v-model="form.siteDescription" maxlength="300" />
          </el-form-item>
          <el-form-item label="kkFileView 地址">
            <el-input v-model="form.kkFileViewUrl" placeholder="http://kkfileview.example.com（留空则 Office 仅下载）" />
          </el-form-item>
          <el-form-item label="对外地址">
            <el-input v-model="form.publicUrl" placeholder="https://gitage.example.com（留空则按请求地址推导）" />
            <div class="faint field-hint">对外地址（public_url）保存后立即影响 OAuth/OIDC 回调地址、Webhook 注册地址与 CSRF 来源校验。</div>
          </el-form-item>
          <el-form-item label="站点时区">
            <el-input v-model="form.timezone" placeholder="Asia/Shanghai（留空使用服务器本地时区）" />
            <div class="faint field-hint">IANA 时区名，例如 Asia/Shanghai；前端时间展示统一按此时区格式化。</div>
          </el-form-item>
          <el-form-item label="站点公告">
            <el-input v-model="form.announcement" type="textarea" :rows="2" maxlength="2000" placeholder="非空时在公开站点顶部显示可关闭的公告横幅" />
          </el-form-item>
          <el-form-item label="维护模式">
            <el-switch v-model="form.maintenanceMode" active-text="开启维护" inactive-text="关闭" />
            <div class="faint field-hint">开启后公开站点与公开内容 API 返回维护提示，健康检查、登录页与管理后台不受影响；管理员仍可访问。</div>
          </el-form-item>
          <el-form-item v-if="form.maintenanceMode" label="维护提示文案">
            <el-input v-model="form.maintenanceMessage" type="textarea" :rows="2" maxlength="1000" placeholder="站点正在维护，请稍后访问" />
          </el-form-item>
          <el-form-item label="允许下载文件">
            <el-switch v-model="form.allowDownload" active-text="允许下载" inactive-text="禁止下载（默认）" />
            <div class="faint field-hint">对应 content.allow_download。关闭时 /raw?...&download 等显式下载请求返回 403，前端隐藏下载入口；在线预览不受影响。</div>
          </el-form-item>
          <el-form-item label="允许匿名访问内容">
            <el-switch v-model="form.allowAnonymous" active-text="允许匿名访问" inactive-text="仅登录后访问" />
            <div class="faint field-hint">对应 content.allow_anonymous。关闭后匿名用户访问公开内容 API 与 /raw 返回 401，需登录后再按仓库可见性授权访问。</div>
          </el-form-item>
          <el-form-item label="新绑定默认可见性">
            <el-select v-model="form.defaultVisibility" style="width: 100%">
              <el-option label="公开（默认）" value="public" />
              <el-option label="任意登录用户" value="logged_in" />
              <el-option label="仅所有者、管理员与授权用户" value="restricted" />
              <el-option label="仅管理员" value="admin_only" />
            </el-select>
          </el-form-item>
          <el-form-item>
            <el-button type="primary" :loading="savingSection === 'site'" :disabled="readonly || !siteDirty" @click="saveSection('site')">保存站点与访问配置</el-button>
            <span v-if="siteDirty" class="dirty-hint" role="status">有未保存的修改</span>
            <span v-else class="faint save-hint">保存后立即生效，并写入数据库 settings 表</span>
          </el-form-item>
        </el-form>
      </div>

      <div class="admin-section">
        <h2>运行期配置 · 内容默认模板</h2>
        <p class="hint">当仓库分支缺少内容配置文件（gitage.config.json / .yml / .yaml / .toml）时使用以下默认内容配置（与现有内置默认一致）。</p>
        <el-form :disabled="readonly" :label-position="formLabelPosition" :label-width="isNarrow ? 'auto' : '180px'" style="max-width: 760px" @submit.prevent>
          <el-form-item label="默认 type">
            <el-radio-group v-model="form.defaultType">
              <el-radio value="">静态站点（默认）</el-radio>
              <el-radio value="markdown">Markdown 文档站</el-radio>
            </el-radio-group>
            <div class="faint field-hint">
              静态站点：适用于普通 HTML/CSS/JS 静态站点、前端构建产物；默认首页为 index.html，按文件原样提供访问与目录浏览。<br />
              Markdown 文档站：适用于 docs/ 下的 Markdown 文档仓库；默认首页为 index.md（不存在时回退 readme.md），按文档阅读视图展示。
            </div>
          </el-form-item>
          <el-form-item label="默认 path">
            <el-input v-model="form.defaultPath" maxlength="300" placeholder="docs" />
          </el-form-item>
          <el-form-item label="默认 index">
            <el-input v-model="form.defaultIndex" maxlength="300" placeholder="留空按 type 自动推导（index.md / index.html）" />
          </el-form-item>
          <el-form-item label="默认 tag 部署">
            <el-switch v-model="form.defaultTag" />
          </el-form-item>
          <el-form-item label="默认 ignore">
            <el-input v-model="form.defaultIgnore" placeholder="*.tmp, node_modules（逗号分隔，留空不忽略）" />
          </el-form-item>
          <el-form-item>
            <el-button type="primary" :loading="savingSection === 'content'" :disabled="readonly || !contentDirty" @click="saveSection('content')">保存内容模板配置</el-button>
            <span v-if="contentDirty" class="dirty-hint" role="status">有未保存的修改</span>
          </el-form-item>
        </el-form>
      </div>

      <div class="admin-section">
        <h2>运行期配置 · 部署与运维</h2>
        <el-form :disabled="readonly" :label-position="formLabelPosition" :label-width="isNarrow ? 'auto' : '200px'" style="max-width: 780px" @submit.prevent>
          <el-form-item label="部署并发上限">
            <el-input-number v-model="form.deployMaxConcurrent" :min="1" :max="16" />
            <div class="faint field-hint">对应 deploy.max_concurrent（1-16），保存后立即作用于部署队列调度。</div>
          </el-form-item>
          <el-form-item label="新绑定默认自动部署">
            <el-switch v-model="form.deployAutoEnabledDefault" />
            <div class="faint field-hint">对应 deploy.auto_enabled_default；关闭后新建仓库绑定默认不自动部署，可单独开启。</div>
          </el-form-item>
          <el-form-item label="部署任务保留天数">
            <el-input-number v-model="form.deployRetentionDays" :min="0" :max="3650" />
            <div class="faint field-hint">对应 deploy.retention_days（0 表示不按时间清理）；仅清理成功的终态任务，排队中/执行中任务永不清理。</div>
          </el-form-item>
          <el-form-item label="部署任务最大保留条数">
            <el-input-number v-model="form.deployMaxTasks" :min="0" :max="100000" />
            <div class="faint field-hint">对应 deploy.max_tasks（0 表示不限制）；超出时清理最旧的终态任务。</div>
          </el-form-item>
          <el-form-item label="Webhook 自动维护">
            <el-switch v-model="form.hookAutoSync" />
            <div class="faint field-hint">对应 hook.auto_sync：服务启动、凭据变更、新增绑定与手动注册时幂等对齐平台 Webhook；更新绑定仅写库，Hook 名称变更需重新注册同步；失败仅记录日志/审计，不阻断主流程。</div>
          </el-form-item>
          <el-form-item label="部署失败通知地址">
            <el-input v-model="form.notifyUrl" placeholder="https://hooks.example.com/deploy（留空不通知）" />
            <div class="faint field-hint">对应 notify.deploy_failure_webhook_url：仅支持 http/https，拒绝本机/链路本地/组播地址；失败时异步 POST 精简 JSON 并有限重试。</div>
          </el-form-item>
          <el-form-item label="非管理员平台功能开关">
            <el-switch v-model="form.userFeaturesEnabled" active-text="允许" inactive-text="关闭" />
            <div class="faint field-hint">对应 platform.user_features_enabled：关闭后非管理员（含可信用户）不可创建凭据/绑定/手动部署，管理员不受影响。</div>
          </el-form-item>
          <el-form-item label="审计日志保留天数">
            <el-input-number v-model="form.auditRetentionDays" :min="0" :max="3650" />
            <div class="faint field-hint">对应 audit.retention_days（0 表示永久保留），后台定时清理。</div>
          </el-form-item>
          <el-form-item label="应用日志级别">
            <el-select v-model="form.logLevel" style="width: 160px">
              <el-option label="debug" value="debug" />
              <el-option label="info" value="info" />
              <el-option label="warn" value="warn" />
              <el-option label="error" value="error" />
            </el-select>
            <div class="faint field-hint">对应 log.level：保存后通过 LevelVar 立即生效并持久化，重启后继续保持；访问日志开关/独立文件/轮转参数在 config.yaml 的 log 段配置。</div>
          </el-form-item>
          <el-form-item>
            <el-button type="primary" :loading="savingSection === 'deploy'" :disabled="readonly || !deployDirty" @click="saveSection('deploy')">保存部署与运维配置</el-button>
            <span v-if="deployDirty" class="dirty-hint" role="status">有未保存的修改</span>
          </el-form-item>
        </el-form>
      </div>

      <div class="admin-section">
        <h2>外部身份认证</h2>
        <p class="hint">密钥类字段为只写：留空表示保持现有值不变；保存后立即生效并重载外部登录提供方。</p>
        <el-form :disabled="readonly" :label-position="formLabelPosition" :label-width="isNarrow ? 'auto' : '190px'" style="max-width: 760px" @submit.prevent>
          <el-form-item label="本地自助注册">
            <el-switch v-model="authForm.localRegistration" active-text="允许注册" inactive-text="关闭注册" />
            <div class="faint field-hint">对应 auth.local.registration_enabled；关闭后登录页不再显示注册入口。默认关闭。</div>
            <div v-if="authForm.localRegistration" class="field-warning">
              安全提示：开启后任何可访问站点的人都可注册账号；自助注册账号默认不可信，不能创建平台凭据、仓库绑定或手动部署，需管理员在用户管理中授权为「可信用户」后方可使用平台功能。
            </div>
          </el-form-item>
          <el-form-item label="注册审批">
            <el-switch v-model="authForm.registrationApproval" active-text="需管理员审批" inactive-text="注册后立即可用" />
            <div class="faint field-hint">对应 auth.local.registration_approval（默认开启）。开启时自助注册账号为待审批/未启用状态，管理员批准后方可登录。</div>
          </el-form-item>
          <el-form-item label="注册限流/登录限流">
            <el-input-number v-model="authForm.loginRateLimit" :min="1" :max="1000" />
            <div class="faint field-hint">对应 security.login_rate_limit：每 5 分钟每 (IP+用户名) 允许的失败次数（注册/初始化限流按 min(上限,5) 自动推导），保存后立即生效。</div>
          </el-form-item>
          <el-form-item label="会话有效期（小时）">
            <el-input-number v-model="authForm.sessionTtlHours" :min="1" :max="8760" />
            <div class="faint field-hint">对应 security.session_ttl_hours（1-8760，默认 168），作用于新创建的会话与滑动续期。</div>
          </el-form-item>
          <el-form-item label="密码最小长度">
            <el-input-number v-model="authForm.passwordMinLength" :min="8" :max="64" />
            <div class="faint field-hint">对应 auth.local.password_min_length（8-64，默认 8）；统一应用于创建用户、重置密码、自助注册与修改密码，存量账号不受影响。</div>
            <div class="faint field-hint">当前生效要求：{{ currentPasswordPolicyHint }}</div>
          </el-form-item>
          <el-form-item label="密码复杂度要求">
            <el-checkbox v-model="authForm.passwordRequireUpper">大写字母</el-checkbox>
            <el-checkbox v-model="authForm.passwordRequireLower">小写字母</el-checkbox>
            <el-checkbox v-model="authForm.passwordRequireDigit">数字</el-checkbox>
            <el-checkbox v-model="authForm.passwordRequireSymbol">符号</el-checkbox>
          </el-form-item>
          <el-form-item label="每用户凭据上限">
            <el-input-number v-model="authForm.userMaxCredentials" :min="0" :max="100000" />
            <div class="faint field-hint">对应 auth.local.user_max_credentials（0=不限，默认 0）；管理员不受限。</div>
          </el-form-item>
          <el-form-item label="每用户仓库绑定上限">
            <el-input-number v-model="authForm.userMaxBindings" :min="0" :max="100000" />
            <div class="faint field-hint">对应 auth.local.user_max_bindings（0=不限，默认 0）；管理员不受限。</div>
          </el-form-item>
        </el-form>

        <el-tabs v-model="authTab">
          <el-tab-pane label="OIDC" name="oidc">
            <el-form :disabled="readonly" :label-position="formLabelPosition" :label-width="isNarrow ? 'auto' : '170px'" style="max-width: 720px" @submit.prevent>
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
            <el-form :disabled="readonly" :label-position="formLabelPosition" :label-width="isNarrow ? 'auto' : '170px'" style="max-width: 720px" @submit.prevent>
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
            <el-form :disabled="readonly" :label-position="formLabelPosition" :label-width="isNarrow ? 'auto' : '170px'" style="max-width: 720px" @submit.prevent>
              <el-form-item label="启用 LDAP">
                <el-switch v-model="authForm.ldapEnabled" />
                <div v-if="ldapStatusText" class="field-hint" :class="{ 'field-error': ldapStatusIsError }">{{ ldapStatusText }}</div>
              </el-form-item>
              <el-form-item label="LDAP URL">
                <el-input v-model="authForm.ldapUrl" placeholder="ldaps://ldap.example.com:636 或 ldap://ldap.example.com:389" />
              </el-form-item>
              <el-form-item label="StartTLS">
                <el-switch v-model="authForm.ldapStartTls" />
                <div class="field-hint">
                  仅对 ldap:// 生效：开启后先建立连接再升级为 TLS；ldaps:// 始终使用 TLS，无需开启。
                </div>
                <div v-if="ldapPlaintext" class="field-warning">
                  当前使用未加密的 ldap:// 明文连接，Bind 凭据与用户密码将以明文传输；建议启用 StartTLS 或改用 ldaps://。
                </div>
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
            基于对外地址{{ config.server?.publicUrl ? '' : '；当前未配置对外地址，暂以浏览器当前地址展示' }}。
          </div>
        </div>

        <div class="section-footer">
          <el-button type="primary" :loading="savingAuth" :disabled="readonly || !authDirty" @click="saveAuthConfig">保存认证配置</el-button>
          <span v-if="authDirty" class="dirty-hint" role="status">有未保存的修改</span>
          <span v-else class="faint">保存后立即生效并重载外部登录提供方</span>
        </div>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, h, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { onBeforeRouteLeave } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { adminGetConfig, adminPatchConfig } from '@/api'
import { errorMessage } from '@/api/client'
import { useAuthStore } from '@/stores/auth'
import { useNarrowScreen } from '@/utils/responsive'
import { passwordPolicyHint } from '@/utils/password'

const auth = useAuthStore()
const readonly = computed(() => !auth.canWriteAdmin)
const isNarrow = useNarrowScreen()
const formLabelPosition = computed<'top' | 'right'>(() => (isNarrow.value ? 'top' : 'right'))

const config = ref<Record<string, any> | null>(null)
const loading = ref(true)
const savingSection = ref<'' | 'site' | 'content' | 'deploy'>('')
const savingAuth = ref(false)
const error = ref('')
const authTab = ref<'oidc' | 'oauth2' | 'ldap'>('oidc')

const form = reactive({
  siteName: '',
  siteDescription: '',
  kkFileViewUrl: '',
  publicUrl: '',
  timezone: '',
  announcement: '',
  maintenanceMode: false,
  maintenanceMessage: '',
  allowDownload: false,
  allowAnonymous: true,
  defaultVisibility: 'public',
  defaultType: '',
  defaultPath: 'docs',
  defaultIndex: '',
  defaultTag: false,
  defaultIgnore: '',
  deployMaxConcurrent: 3,
  deployAutoEnabledDefault: true,
  deployRetentionDays: 90,
  deployMaxTasks: 1000,
  hookAutoSync: true,
  notifyUrl: '',
  userFeaturesEnabled: true,
  auditRetentionDays: 180,
  logLevel: 'info',
})

const authForm = reactive({
  localRegistration: false,
  registrationApproval: true,
  loginRateLimit: 10,
  sessionTtlHours: 168,
  passwordMinLength: 8,
  passwordRequireUpper: false,
  passwordRequireLower: false,
  passwordRequireDigit: false,
  passwordRequireSymbol: false,
  userMaxCredentials: 0,
  userMaxBindings: 0,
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
const ldapPlaintext = computed(() => /^ldap:\/\//i.test(authForm.ldapUrl.trim()) && !authForm.ldapStartTls)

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

function applyRuntimeForm(cfg: Record<string, any>) {
  const site = cfg.site || {}
  const server = cfg.server || {}
  const content = cfg.content || {}
  const deploy = cfg.deploy || {}
  const hook = cfg.hook || {}
  const notify = cfg.notify || {}
  const platformCfg = cfg.platform || {}
  const audit = cfg.audit || {}
  form.siteName = site.name || ''
  form.siteDescription = site.description || ''
  form.kkFileViewUrl = cfg.preview?.kkfileviewUrl || ''
  form.publicUrl = server.publicUrl || ''
  form.timezone = site.timezone || ''
  form.announcement = site.announcement || ''
  form.maintenanceMode = !!site.maintenanceMode
  form.maintenanceMessage = site.maintenanceMessage || ''
  form.allowDownload = !!content.allowDownload
  form.allowAnonymous = content.allowAnonymous !== false
  form.defaultVisibility = content.defaultVisibility || 'public'
  form.defaultType = content.defaultType || ''
  form.defaultPath = content.defaultPath || 'docs'
  form.defaultIndex = content.defaultIndex || ''
  form.defaultTag = !!content.defaultTag
  form.defaultIgnore = listToText(content.defaultIgnore)
  form.deployMaxConcurrent = Number(deploy.maxConcurrent ?? 3)
  form.deployAutoEnabledDefault = deploy.autoEnabledDefault !== false
  form.deployRetentionDays = Number(deploy.retentionDays ?? 90)
  form.deployMaxTasks = Number(deploy.maxTasks ?? 1000)
  form.hookAutoSync = hook.autoSync !== false
  form.notifyUrl = notify.deployFailureWebhookUrl || ''
  form.userFeaturesEnabled = platformCfg.userFeaturesEnabled !== false
  form.auditRetentionDays = Number(audit.retentionDays ?? 180)
  form.logLevel = String(cfg.log?.effectiveLevel || cfg.log?.level || 'info')
}

function applyAuthForm(cfg: Record<string, any>) {
  const a = cfg.auth || {}
  const security = cfg.security || {}
  authForm.localRegistration = !!a.local?.registrationEnabled
  authForm.registrationApproval = a.local?.registrationApproval !== false
  authForm.loginRateLimit = Number(security.loginRateLimit ?? 10)
  authForm.sessionTtlHours = Number(security.sessionTtlHours ?? 168)
  authForm.passwordMinLength = Number(a.local?.passwordMinLength ?? 8)
  authForm.passwordRequireUpper = !!a.local?.passwordRequireUpper
  authForm.passwordRequireLower = !!a.local?.passwordRequireLower
  authForm.passwordRequireDigit = !!a.local?.passwordRequireDigit
  authForm.passwordRequireSymbol = !!a.local?.passwordRequireSymbol
  authForm.userMaxCredentials = Number(a.local?.userMaxCredentials ?? 0)
  authForm.userMaxBindings = Number(a.local?.userMaxBindings ?? 0)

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

function diffNumber(patch: Record<string, unknown>, key: string, value: number, original: unknown) {
  const prev = typeof original === 'number' ? original : Number(original ?? value)
  if (Number(value) !== prev) patch[key] = Number(value)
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
    applyRuntimeForm(cfg)
    applyAuthForm(cfg)
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

function buildSitePatch(): Record<string, unknown> {
  const cfgNow = config.value || {}
  const patch: Record<string, unknown> = {}
  diffString(patch, 'site.name', form.siteName, cfgNow.site?.name)
  diffString(patch, 'site.description', form.siteDescription, cfgNow.site?.description)
  diffString(patch, 'preview.kkfileview_url', form.kkFileViewUrl, cfgNow.preview?.kkfileviewUrl)
  diffString(patch, 'server.public_url', form.publicUrl, cfgNow.server?.publicUrl)
  diffString(patch, 'site.timezone', form.timezone, cfgNow.site?.timezone)
  diffString(patch, 'site.announcement', form.announcement, cfgNow.site?.announcement)
  diffBool(patch, 'site.maintenance_mode', form.maintenanceMode, cfgNow.site?.maintenanceMode)
  diffString(patch, 'site.maintenance_message', form.maintenanceMessage, cfgNow.site?.maintenanceMessage)
  diffBool(patch, 'content.allow_download', form.allowDownload, cfgNow.content?.allowDownload)
  diffBool(patch, 'content.allow_anonymous', form.allowAnonymous, cfgNow.content?.allowAnonymous !== false)
  diffString(patch, 'content.default_visibility', form.defaultVisibility, cfgNow.content?.defaultVisibility || 'public')
  return patch
}

function buildContentPatch(): Record<string, unknown> {
  const cfgNow = config.value || {}
  const patch: Record<string, unknown> = {}
  diffString(patch, 'content.default_type', form.defaultType, cfgNow.content?.defaultType || '')
  diffString(patch, 'content.default_path', form.defaultPath, cfgNow.content?.defaultPath || 'docs')
  diffString(patch, 'content.default_index', form.defaultIndex, cfgNow.content?.defaultIndex || '')
  diffBool(patch, 'content.default_tag', form.defaultTag, cfgNow.content?.defaultTag)
  diffList(patch, 'content.default_ignore', form.defaultIgnore, cfgNow.content?.defaultIgnore)
  return patch
}

function buildDeployPatch(): Record<string, unknown> {
  const cfgNow = config.value || {}
  const patch: Record<string, unknown> = {}
  diffNumber(patch, 'deploy.max_concurrent', form.deployMaxConcurrent, cfgNow.deploy?.maxConcurrent)
  diffBool(patch, 'deploy.auto_enabled_default', form.deployAutoEnabledDefault, cfgNow.deploy?.autoEnabledDefault !== false)
  diffNumber(patch, 'deploy.retention_days', form.deployRetentionDays, cfgNow.deploy?.retentionDays)
  diffNumber(patch, 'deploy.max_tasks', form.deployMaxTasks, cfgNow.deploy?.maxTasks)
  diffBool(patch, 'hook.auto_sync', form.hookAutoSync, cfgNow.hook?.autoSync !== false)
  diffString(patch, 'notify.deploy_failure_webhook_url', form.notifyUrl, cfgNow.notify?.deployFailureWebhookUrl || '')
  diffBool(patch, 'platform.user_features_enabled', form.userFeaturesEnabled, cfgNow.platform?.userFeaturesEnabled !== false)
  diffNumber(patch, 'audit.retention_days', form.auditRetentionDays, cfgNow.audit?.retentionDays)
  diffString(patch, 'log.level', form.logLevel, cfgNow.log?.level || 'info')
  return patch
}

function buildAuthPatch(): Record<string, unknown> {
  const a = config.value?.auth || {}
  const oidc = a.oidc || {}
  const oauth2 = a.oauth2 || {}
  const ldap = a.ldap || {}
  const patch: Record<string, unknown> = {}

  diffBool(patch, 'auth.local.registration_enabled', authForm.localRegistration, a.local?.registrationEnabled)
  diffBool(patch, 'auth.local.registration_approval', authForm.registrationApproval, a.local?.registrationApproval !== false)
  diffNumber(patch, 'security.login_rate_limit', authForm.loginRateLimit, config.value?.security?.loginRateLimit)
  diffNumber(patch, 'security.session_ttl_hours', authForm.sessionTtlHours, config.value?.security?.sessionTtlHours)
  diffNumber(patch, 'auth.local.password_min_length', authForm.passwordMinLength, a.local?.passwordMinLength)
  diffBool(patch, 'auth.local.password_require_upper', authForm.passwordRequireUpper, a.local?.passwordRequireUpper)
  diffBool(patch, 'auth.local.password_require_lower', authForm.passwordRequireLower, a.local?.passwordRequireLower)
  diffBool(patch, 'auth.local.password_require_digit', authForm.passwordRequireDigit, a.local?.passwordRequireDigit)
  diffBool(patch, 'auth.local.password_require_symbol', authForm.passwordRequireSymbol, a.local?.passwordRequireSymbol)
  diffNumber(patch, 'auth.local.user_max_credentials', authForm.userMaxCredentials, a.local?.userMaxCredentials)
  diffNumber(patch, 'auth.local.user_max_bindings', authForm.userMaxBindings, a.local?.userMaxBindings)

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
  return patch
}

const siteDirty = computed(() => Object.keys(buildSitePatch()).length > 0)
const contentDirty = computed(() => Object.keys(buildContentPatch()).length > 0)
const deployDirty = computed(() => Object.keys(buildDeployPatch()).length > 0)
const authDirty = computed(() => Object.keys(buildAuthPatch()).length > 0)
const hasUnsaved = computed(() => siteDirty.value || contentDirty.value || deployDirty.value || authDirty.value)

const currentPasswordPolicyHint = computed(() =>
  passwordPolicyHint({
    minLength: authForm.passwordMinLength,
    requireUpper: authForm.passwordRequireUpper,
    requireLower: authForm.passwordRequireLower,
    requireDigit: authForm.passwordRequireDigit,
    requireSymbol: authForm.passwordRequireSymbol,
  }),
)

function impactfulMessages(patch: Record<string, unknown>): string[] {
  const messages: string[] = []
  if (patch['site.maintenance_mode'] === true) {
    messages.push('开启维护模式后，公开站点与公开内容接口将向访客显示维护提示，仅管理员可继续访问。')
  }
  if (patch['site.maintenance_mode'] === false) {
    messages.push('关闭维护模式后，公开站点将立即恢复对外访问。')
  }
  if (patch['content.allow_anonymous'] === false) {
    messages.push('关闭匿名访问后，未登录访客将无法查看公开站点与公开内容。')
  }
  if (patch['content.allow_download'] === true) {
    messages.push('开启文件下载后，访客可下载已发布项目的原始文件。')
  }
  if (patch['platform.user_features_enabled'] === false) {
    messages.push('关闭平台功能开关后，普通用户（含可信用户）将无法创建凭据、绑定仓库或手动部署。')
  }
  if (patch['hook.auto_sync'] === false) {
    messages.push('关闭 Webhook 自动维护后，凭据/绑定变更时不再自动对齐平台 Webhook。')
  }
  if (patch['auth.local.registration_enabled'] === true) {
    messages.push('开启自助注册后，任何可访问站点的人都可以注册账号；自助注册账号默认不可创建平台凭据、仓库绑定或手动部署。')
  }
  if (patch['auth.local.registration_approval'] === false) {
    messages.push('关闭注册审批后，自助注册账号无需管理员批准即可直接登录。')
  }
  for (const [key, label] of [
    ['auth.oidc.enabled', 'OIDC'],
    ['auth.oauth2.enabled', 'OAuth2'],
    ['auth.ldap.enabled', 'LDAP'],
  ] as const) {
    if (patch[key] === true) {
      messages.push(`启用 ${label} 外部登录后，对应登录入口将对访客开放（请确认配置已完整且可用）。`)
    }
  }
  return messages
}

async function confirmImpactfulChanges(patch: Record<string, unknown>): Promise<boolean> {
  const messages = impactfulMessages(patch)
  if (messages.length === 0) return true
  try {
    await ElMessageBox.confirm(
      h(
        'div',
        { style: 'display:flex;flex-direction:column;gap:6px;line-height:1.6' },
        messages.map((m) => h('span', m)),
      ),
      '确认保存影响较大的配置',
      { type: 'warning', confirmButtonText: '确认保存', cancelButtonText: '取消' },
    )
    return true
  } catch {
    return false
  }
}

async function saveSection(section: 'site' | 'content' | 'deploy') {
  if (readonly.value) return
  const patch = section === 'site' ? buildSitePatch() : section === 'content' ? buildContentPatch() : buildDeployPatch()
  if (Object.keys(patch).length === 0) {
    ElMessage.info('当前区块没有需要保存的修改')
    return
  }
  if (!(await confirmImpactfulChanges(patch))) return
  savingSection.value = section
  try {
    const cfg = await adminPatchConfig(patch)
    config.value = cfg
    applyRuntimeForm(cfg)
    ElMessage.success('运行期配置已保存')
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    savingSection.value = ''
  }
}

async function saveAuthConfig() {
  if (readonly.value) return
  const patch = buildAuthPatch()
  if (Object.keys(patch).length === 0) {
    ElMessage.info('没有需要保存的认证配置修改')
    return
  }
  if (!(await confirmImpactfulChanges(patch))) return
  savingAuth.value = true
  try {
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

function onBeforeUnload(e: BeforeUnloadEvent) {
  if (!hasUnsaved.value) return
  e.preventDefault()
  e.returnValue = ''
}

onBeforeRouteLeave(async () => {
  if (!hasUnsaved.value) return true
  try {
    await ElMessageBox.confirm('当前页面有未保存的修改，确定离开并放弃这些修改吗？', '未保存的修改', {
      type: 'warning',
      confirmButtonText: '离开并放弃修改',
      cancelButtonText: '留在本页',
    })
    return true
  } catch {
    return false
  }
})

onMounted(() => {
  window.addEventListener('beforeunload', onBeforeUnload)
  loadAll()
})

onBeforeUnmount(() => {
  window.removeEventListener('beforeunload', onBeforeUnload)
})
</script>

<style scoped>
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
.dirty-hint {
  margin-left: 8px;
  font-size: 12px;
  color: var(--warning);
  font-weight: 500;
}
.save-hint {
  margin-left: 8px;
}
.field-warning {
  width: 100%;
  margin-top: 4px;
  line-height: 1.5;
  font-size: 12px;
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
  font-size: 12px;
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
.section-footer {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  margin-top: 18px;
  padding-top: 14px;
  border-top: 1px solid var(--border);
}
.section-footer .dirty-hint {
  margin-left: 0;
}
@media (max-width: 767px) {
  .section-head-row {
    align-items: flex-start;
  }
  .section-footer {
    align-items: stretch;
  }
  .section-footer .el-button {
    width: 100%;
  }
}
</style>
