<template>
  <button type="button" class="onboarding-trigger" :class="buttonClass" :aria-label="`打开${title}`" @click="openGuide">{{ triggerText }}</button>
  <el-dialog
    v-model="visible"
    :title="title"
    width="min(560px, 94vw)"
    append-to-body
    destroy-on-close
    class="onboarding-dialog"
    @closed="onClosed"
  >
    <div class="onboarding-body" role="region" :aria-label="title">
      <div class="onboarding-progress" role="status" aria-live="polite">
        <span class="progress-dots" aria-hidden="true">
          <span v-for="(s, idx) in steps" :key="s.title" class="dot" :class="{ active: idx === stepIndex, done: idx < stepIndex }"></span>
        </span>
        <span class="progress-text">第 {{ stepIndex + 1 }} / {{ steps.length }} 步</span>
      </div>
      <div class="onboarding-step" aria-live="polite">
        <h3 class="step-title">{{ current.title }}</h3>
        <p class="step-desc">{{ current.description }}</p>
        <ul v-if="current.tips && current.tips.length" class="step-tips">
          <li v-for="tip in current.tips" :key="tip">{{ tip }}</li>
        </ul>
      </div>
    </div>
    <template #footer>
      <div class="onboarding-footer">
        <el-button text @click="skip">跳过引导</el-button>
        <el-button text @click="dismissForever">不再自动显示</el-button>
        <span class="spacer"></span>
        <el-button v-if="stepIndex > 0" @click="prev">上一步</el-button>
        <el-button v-if="stepIndex < steps.length - 1" type="primary" @click="next">下一步</el-button>
        <el-button v-else type="primary" @click="finish">完成</el-button>
      </div>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'

interface Step {
  title: string
  description: string
  tips?: string[]
}

const props = withDefaults(
  defineProps<{
    scope: 'public' | 'admin'
    userId?: string
    role?: string
    triggerText?: string
    buttonClass?: string
  }>(),
  { triggerText: '使用引导', buttonClass: '' },
)

const visible = ref(false)
const stepIndex = ref(0)
const finished = ref(false)
const autoOpenedKeys = new Set<string>()

const publicSteps: Step[] = [
  {
    title: '浏览已发布的文档站点',
    description: '首页展示最近更新的项目和文件变动，顶部「项目」可查看全部已部署的仓库分支。',
    tips: ['点击仓库名进入对应分支的文档首页或目录浏览视图。'],
  },
  {
    title: '阅读文档与浏览目录',
    description: '文档页左侧是目录树，支持 Markdown、代码、文本、图片、PDF 等预览；目录浏览页可按名称/更新时间排序与筛选。',
    tips: ['桌面端可点击「放大」进入专注阅读模式。'],
  },
  {
    title: '搜索文件与最近更新',
    description: '在搜索框输入文件名或路径片段（含 /）可快速定位文件；点击「最近更新」查看该分支近期变动的文件。',
    tips: ['最近更新只展示允许公开显示的文件，不会包含隐藏或内部文件。'],
  },
  {
    title: '登录与管理入口',
    description: '右上角「登录 / 注册」进入管理后台。登录后可看到个人资料、会话管理；具备权限的用户可管理凭据、仓库绑定与部署任务。',
    tips: ['管理员可在管理后台「系统管理」中配置站点、用户、仓库与运维策略。'],
  },
]

const adminUserSteps: Step[] = [
  {
    title: '个人资料与会话安全',
    description: '在「个人资料」中维护显示名称、邮箱与密码，并查看、注销自己的登录会话；修改密码后其他会话会自动失效。',
  },
  {
    title: '我的凭据',
    description: '凭据用于访问 Git 平台（Gitea/Gogs/GitLab/GitHub），密钥加密存储且不会在页面或日志中明文展示。',
    tips: ['需要通过管理员授权「可信用户」后才可使用平台功能（除非你是管理员）。'],
  },
  {
    title: '我的仓库与可见性',
    description: '绑定仓库与分支后可注册 Webhook、手动部署，并在「可见性」中设置公开/登录可见/指定用户可见/仅管理员。',
    tips: ['仓库所有者可自行设置授权用户列表；支持搜索用户名并多选授权。'],
  },
  {
    title: '我的部署任务',
    description: '查看 Webhook 与手动触发的部署任务状态、提交信息与失败原因；失败任务可重试。',
  },
  {
    title: '平台功能开关与配额',
    description: '管理员可关闭平台功能总开关、设置每用户凭据/绑定配额、密码策略与会话有效期；无权限时页面会给出明确提示。',
  },
]

const adminStaffSteps: Step[] = [
  {
    title: '个人资料与会话安全',
    description: '在「个人资料」中维护账号信息与密码，查看和注销自己的登录会话。',
  },
  {
    title: '用户管理',
    description: '创建/编辑/禁用用户、分配角色（管理员、普通用户、只读审计员）、开关「可信用户」授权、审批自助注册账号并管理在线会话。',
    tips: ['只读审计员可查看管理后台只读页面，但不能执行任何写操作。'],
  },
  {
    title: '凭据与仓库治理',
    description: '管理全部凭据与仓库绑定：强制禁用/启用凭据、转移仓库归属、配置可见性与授权用户、注册/更新/删除 Webhook。',
  },
  {
    title: '部署任务',
    description: '查看全部部署任务与失败原因，支持失败重试；部署并发度、任务保留策略与失败通知可在系统设置中配置。',
  },
  {
    title: '系统设置',
    description: '运行期配置站点公告、维护模式、默认可见性、下载/匿名访问开关、密码策略、配额、时区、部署与 Webhook 自动维护等，保存后立即生效。',
  },
  {
    title: '系统状态与审计日志',
    description: '在「系统状态」查看资源占用、在线会话并强制下线；在「审计日志」追踪配置、用户、仓库与安全相关操作。',
  },
]

const steps = computed<Step[]>(() => {
  if (props.scope === 'public') return publicSteps
  if (props.role === 'admin' || props.role === 'auditor') return adminStaffSteps
  return adminUserSteps
})

const current = computed<Step>(() => steps.value[Math.min(stepIndex.value, steps.value.length - 1)])

const title = computed(() => (props.scope === 'public' ? '公开站点使用引导' : '管理后台使用引导'))

const storageKey = computed(() => {
  if (props.scope === 'public') return 'gitage.onboarding.public.v1.done'
  return `gitage.onboarding.admin.${props.userId || 'anon'}.v1.done`
})

function readDone(): boolean {
  try {
    return localStorage.getItem(storageKey.value) === '1'
  } catch {
    return false
  }
}

function persistDone() {
  try {
    localStorage.setItem(storageKey.value, '1')
  } catch {
    // storage unavailable; guide will simply reappear next visit
  }
}

function openGuide() {
  stepIndex.value = 0
  visible.value = true
}

function next() {
  if (stepIndex.value < steps.value.length - 1) stepIndex.value++
}

function prev() {
  if (stepIndex.value > 0) stepIndex.value--
}

function skip() {
  finished.value = true
  visible.value = false
}

function finish() {
  finished.value = true
  visible.value = false
}

function dismissForever() {
  try {
    localStorage.setItem('gitage.onboarding.disableAuto', '1')
  } catch {
    // storage unavailable
  }
  finished.value = true
  visible.value = false
}

function onClosed() {
  // Closing via X/ESC counts as completing the guide so it does not auto-open again.
  if (!finished.value) persistDone()
  else persistDone()
  finished.value = false
}

function autoDisabled(): boolean {
  try {
    return localStorage.getItem('gitage.onboarding.disableAuto') === '1'
  } catch {
    return false
  }
}

onMounted(() => {
  if (autoDisabled() || readDone()) return
  // Multiple trigger instances (desktop header + mobile menu) share one storage key;
  // only the first instance auto-opens the guide.
  const key = storageKey.value
  if (autoOpenedKeys.has(key)) return
  autoOpenedKeys.add(key)
  stepIndex.value = 0
  window.setTimeout(() => {
    if (!readDone() && !autoDisabled()) visible.value = true
  }, 350)
})
</script>

<style scoped>
.onboarding-trigger {
  appearance: none;
  background: transparent;
  border: 1px solid var(--border-strong);
  border-radius: var(--radius-md);
  color: var(--text);
  font: inherit;
  font-size: 13px;
  padding: 4px 10px;
  cursor: pointer;
  white-space: nowrap;
}
.onboarding-trigger:hover {
  border-color: var(--primary);
  color: var(--primary);
}
.onboarding-progress {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-bottom: 14px;
  flex-wrap: wrap;
}
.progress-dots {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.onboarding-progress .dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--border-strong);
  display: inline-block;
}
.onboarding-progress .dot.active {
  background: var(--primary);
  transform: scale(1.15);
}
.onboarding-progress .dot.done {
  background: var(--primary);
  opacity: 0.45;
}
.progress-text {
  margin-left: 6px;
  font-size: 12px;
  color: var(--text-muted);
}
.onboarding-step {
  min-height: 150px;
}
.step-title {
  margin: 0 0 8px;
  font-size: 17px;
  overflow-wrap: anywhere;
}
.step-desc {
  margin: 0;
  color: var(--text-muted);
  line-height: 1.7;
  overflow-wrap: anywhere;
}
.step-tips {
  margin: 12px 0 0;
  padding-left: 1.2em;
  color: var(--text-muted);
  font-size: 13px;
  line-height: 1.7;
}
.step-tips li {
  overflow-wrap: anywhere;
}
.onboarding-footer {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.onboarding-footer .spacer {
  flex: 1;
}
@media (max-width: 767px) {
  .onboarding-step {
    min-height: 120px;
  }
  .onboarding-trigger {
    min-height: 44px;
  }
  .onboarding-footer :deep(.el-button) {
    min-height: 44px;
  }
}
</style>
