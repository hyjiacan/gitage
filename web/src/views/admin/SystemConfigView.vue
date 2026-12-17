<template>
  <div>
    <div class="admin-view-head">
      <div>
        <h1 class="page-title">系统配置</h1>
        <p class="page-subtitle">运行期可修改站点信息与预览地址；路径、认证与安全配置只读展示（来自配置文件与环境变量）。</p>
      </div>
      <el-button :loading="loading" @click="loadAll">刷新</el-button>
    </div>

    <div v-if="error" class="error-alert">
      <span>{{ error }}</span>
      <el-button size="small" @click="loadAll">重试</el-button>
    </div>

    <div v-if="loading && !config" class="loading-block">正在加载系统配置…</div>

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

      <div class="config-grid">
        <div class="admin-section">
          <h2>站点与服务</h2>
          <table class="kv-table">
            <tr><th>监听地址</th><td class="mono-text">{{ config.server?.host }}:{{ config.server?.port }}</td></tr>
            <tr><th>对外地址 (PUBLIC_URL)</th><td class="mono-text">{{ config.server?.publicUrl || '未配置（Webhook 注册与外部登录回调需要配置）' }}</td></tr>
            <tr><th>版本</th><td class="mono-text">{{ health?.version || '—' }}</td></tr>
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

      <div class="admin-section">
        <div class="section-head-row">
          <h2>健康状态</h2>
          <div class="actions-row">
            <el-button size="small" :loading="healthLoading" @click="loadHealth">刷新健康状态</el-button>
            <el-button size="small" type="primary" :loading="rebuilding" @click="rebuild">重建缓存与元信息索引</el-button>
          </div>
        </div>
        <template v-if="health">
          <table class="kv-table">
            <tr>
              <th>总体状态</th>
              <td><span class="status-pill" :class="health.status === 'ok' ? 'status-success' : 'status-failed'"><span class="dot"></span>{{ health.status }}</span></td>
            </tr>
            <tr><th>数据库</th><td>{{ health.database?.ok ? '正常' : '异常' }} <span class="faint mono-text">{{ health.database?.path }}</span></td></tr>
            <tr><th>部署队列</th><td>运行中 {{ health.deploy?.running }} · 排队 {{ health.deploy?.queued }} · 并发上限 {{ health.deploy?.maxConcurrent }}</td></tr>
            <tr><th>文件元信息</th><td>模式 {{ health.fileInfo?.mode }} · 已就绪索引分支 {{ health.fileInfo?.indexedBranches }}</td></tr>
            <tr><th>运行时长</th><td>{{ health.uptimeSeconds }} 秒</td></tr>
          </table>
        </template>
        <div v-else class="hint">健康状态加载中…</div>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { adminGetConfig, adminHealth, adminPatchConfig, adminRebuildCache } from '@/api'
import { errorMessage } from '@/api/client'

const config = ref<Record<string, any> | null>(null)
const health = ref<Record<string, any> | null>(null)
const loading = ref(true)
const healthLoading = ref(false)
const saving = ref(false)
const rebuilding = ref(false)
const error = ref('')

const form = reactive({ siteName: '', siteDescription: '', kkFileViewUrl: '' })

async function loadAll() {
  loading.value = true
  error.value = ''
  try {
    const cfg = await adminGetConfig()
    config.value = cfg
    form.siteName = cfg.site?.name || ''
    form.siteDescription = cfg.site?.description || ''
    form.kkFileViewUrl = cfg.preview?.kkfileviewUrl || ''
    await loadHealth()
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

async function loadHealth() {
  healthLoading.value = true
  try {
    health.value = await adminHealth()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    healthLoading.value = false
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

async function rebuild() {
  rebuilding.value = true
  try {
    const res = await adminRebuildCache()
    ElMessage.success(`缓存已重建：${res.projects} 个项目 / ${res.branches} 个分支，耗时 ${res.elapsedMs} ms`)
    await loadHealth()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    rebuilding.value = false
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
  margin-bottom: 12px;
}
.section-head-row h2 {
  margin: 0;
}
</style>
