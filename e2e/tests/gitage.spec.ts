import { test, expect, type Page } from '@playwright/test'
import path from 'node:path'
import { pathToFileURL } from 'node:url'

const BASE = 'http://127.0.0.1:18197'
const KK = 'http://127.0.0.1:18199'

function trackErrors(page: Page, allow: RegExp[] = []) {
  const errors: string[] = []
  page.on('pageerror', (err) => errors.push('pageerror: ' + err.message))
  page.on('console', (msg) => {
    if (msg.type() !== 'error') return
    const text = msg.text()
    if (allow.some((re) => re.test(text))) return
    errors.push('console: ' + text)
  })
  return errors
}

async function loginAdmin(page: Page, username = 'admin', password = 'admin12345') {
  await page.goto('/manage/login')
  await page.getByPlaceholder('请输入用户名').fill(username)
  await page.getByPlaceholder('请输入密码').fill(password)
  await page.getByRole('button', { name: '登录', exact: true }).click()
  await expect(page).toHaveURL(/\/manage\/profile$/)
}

test.describe.configure({ mode: 'serial' })

test.beforeEach(async ({ page }) => {
  // Keep the first-visit onboarding guide from covering legacy flows; the guide
  // itself is verified in hardening.spec.ts.
  await page.addInitScript(() => {
    try {
      localStorage.setItem('gitage.onboarding.disableAuto', '1')
    } catch {
      // ignore
    }
  })
})

test('1. 公开站点：首页、项目列表、用户页与文档渲染', async ({ page }) => {
  // 有意访问不存在用户页，预期 API 404 会在控制台产生一条资源加载失败日志
  const errors = trackErrors(page, [/Failed to load resource: the server responded with a status of 404/])

  await page.goto('/')
  await expect(page).toHaveTitle(/首页 · Gitage/)
  await expect(page.locator('.app-header .brand')).toHaveText('Gitage E2E')
  await expect(page.locator('h1.page-title')).toHaveCount(0)
  await expect(page.getByRole('heading', { name: '最近项目' })).toBeVisible()
  await expect(page.locator('a.repo-link', { hasText: 'teamcity/docs' }).first()).toBeVisible()
  await expect(page.getByText('团队文档站点（E2E 测试数据）').first()).toBeVisible()
  // 最近更新聚合（lazy 模式从 worktree git log 计算）
  await expect(page.getByRole('heading', { name: '最近更新' })).toBeVisible({ timeout: 15000 })
  await expect(page.locator('.update-item').first()).toContainText(/guide\.md|index\.md/)
  await expect(page.locator('.update-item').first()).toContainText(/fix typo in guide|initial docs import/)

  // 项目列表 + 筛选
  await page.getByRole('link', { name: '项目', exact: true }).click()
  await expect(page).toHaveURL(/\/projects\/$/)
  await expect(page.locator('h1.page-title')).toHaveText('项目列表')
  await expect(page.locator('table.simple-table tbody tr')).toHaveCount(2)
  await expect(page.locator('table.simple-table')).toContainText('feature/x')
  await page.getByPlaceholder(/按用户/).fill('teamcity')
  await page.getByRole('button', { name: '筛选' }).click()
  await expect(page.locator('table.simple-table tbody tr')).toHaveCount(2)
  await page.getByPlaceholder(/按用户/).fill('nobody')
  await page.getByRole('button', { name: '筛选' }).click()
  await expect(page.getByText('没有匹配的项目')).toBeVisible()

  // 用户页
  await page.goto('/projects/teamcity')
  await expect(page.locator('h1.page-title')).toHaveText('用户：teamcity')
  await expect(page.locator('table.simple-table tbody tr')).toHaveCount(2)
  await page.goto('/projects/nobody-x')
  await expect(page.getByText('用户不存在')).toBeVisible()

  // 文档页
  await page.goto('/projects/teamcity/docs/master/')
  await expect(page.locator('.branch-ident')).toContainText('teamcity')
  await expect(page.locator('.branch-ident')).toContainText('master')
  await expect(page.locator('.file-ident')).toContainText('index.md')
  await expect(page.locator('.file-ident')).toContainText('initial docs import')
  await expect(page.locator('.file-ident .file-author')).toContainText('Alice Zhang')
  const md = page.locator('.markdown-body')
  await expect(md.locator('h1')).toHaveText('项目文档')
  await expect(md).toContainText('欢迎使用 Gitage 文档站点')
  await expect(md.locator('table')).toContainText('自动部署')
  await expect(md.locator('pre.hljs code').first()).toContainText('const hello')
  // 图片相对路径被改写为 /raw/... 且可加载
  const img = md.locator('img').first()
  await expect(img).toHaveAttribute('src', '/raw/teamcity/docs/master/image.png')
  await expect.poll(async () => img.evaluate((el: HTMLImageElement) => el.naturalWidth)).toBeGreaterThan(0)
  // Mermaid 渲染为 SVG
  await expect(page.locator('.mermaid-block svg')).toBeVisible({ timeout: 20000 })

  // TOC
  await expect(page.locator('.toc-pane')).toContainText('快速开始')
  await expect(page.locator('.toc-pane')).toContainText('功能特性')

  // 目录树导航
  await expect(page.locator('.catalog-pane')).toContainText('guide.md')
  await page.locator('.catalog-file', { hasText: 'guide.md' }).click()
  await expect(page).toHaveURL(/\/guide\.md$/)
  await expect(md.locator('h1')).toHaveText('使用指南')
  await expect(md).toContainText('这是使用指南正文，已修正拼写错误')
  // 编辑链接
  const editLink = page.getByRole('link', { name: '在 Git 平台编辑' })
  await expect(editLink).toHaveAttribute('href', 'https://git.example.com/teamcity/docs/_edit/master/docs/guide.md')
  // 默认禁止下载：下载入口隐藏（管理员开启后显示，见 hardening.spec.ts）
  await expect(page.getByRole('link', { name: '下载', exact: true })).toHaveCount(0)

  // 多级分支 feature/x
  await page.goto('/projects/teamcity/docs/feature%2Fx/')
  await expect(page.locator('.branch-ident')).toContainText('feature/x')
  await expect(page.locator('.markdown-body h1')).toHaveText('特性分支文档')
  await expect(page.locator('.markdown-body')).toContainText('feature/x 分支的首页')

  expect(errors).toEqual([])
})

test('2. 目录浏览、文件元信息与预览分流', async ({ page }) => {
  const errors = trackErrors(page)

  await page.goto('/projects/teamcity/docs/master/')
  // 从文档页进入目录浏览
  await page.getByRole('link', { name: '目录浏览' }).click()
  await expect(page).toHaveURL(/\/projects\/teamcity\/docs\/master\/\?view=dir$/)
  const rows = page.locator('.explorer-table tbody tr')
  await expect(rows.filter({ hasText: 'guide.md' })).toBeVisible({ timeout: 15000 })
  await expect(rows.filter({ hasText: 'index.md' })).toBeVisible()
  await expect(rows.filter({ hasText: 'ignored.tmp' })).toHaveCount(0)
  await expect(rows.filter({ hasText: 'gitage.config.json' })).toHaveCount(0)
  await expect(rows.filter({ hasText: '中文 文件.md' })).toBeVisible()
  // 子目录在前
  await expect(rows.first()).toContainText('sub')

  // 可见行自动批量加载元信息：guide.md 为 3 小时前提交，显示相对时间 + 提交信息 + 24h 徽标
  const guideRow = rows.filter({ hasText: 'guide.md' })
  await expect(guideRow.locator('.commit-inline, .msg-text').first()).toContainText('fix typo in guide', { timeout: 15000 })
  await expect(guideRow).toContainText('24h 内')
  await expect(guideRow.locator('time.rel-time')).toBeVisible()
  const indexRow = rows.filter({ hasText: 'index.md' })
  await expect(indexRow.locator('.msg-text')).toContainText('initial docs import', { timeout: 15000 })
  await expect(indexRow).not.toContainText('24h 内')

  // 按更新时间筛选：24 小时内只保留最近提交的文件（目录始终保留）
  await page.locator('select.filter-select').selectOption('24h')
  await expect(rows.filter({ hasText: 'guide.md' })).toBeVisible()
  await expect(rows.filter({ hasText: 'index.md' })).toHaveCount(0)
  await expect(rows.filter({ hasText: 'sub' })).toBeVisible()
  await page.locator('select.filter-select').selectOption('all')
  await expect(rows.filter({ hasText: 'index.md' })).toBeVisible()
  // 排序切换
  await page.getByRole('button', { name: '按更新时间' }).click()
  await page.getByRole('button', { name: '切换为降序' }).click()
  await expect(rows.filter({ hasText: 'guide.md' })).toBeVisible()
  // 网格视图
  await page.getByRole('button', { name: '网格' }).click()
  await expect(page.locator('.grid-card').filter({ hasText: 'guide.md' })).toBeVisible()
  await page.getByRole('button', { name: '列表' }).click()

  // 图片预览
  await rows.filter({ hasText: 'image.png' }).getByRole('button', { name: 'image.png' }).click()
  await expect(page).toHaveURL(/\/image\.png$/)
  const previewImg = page.locator('img.preview-image')
  await expect(previewImg).toBeVisible()
  await expect.poll(async () => previewImg.evaluate((el: HTMLImageElement) => el.naturalWidth)).toBeGreaterThan(0)

  // Office 文档 → kkFileView sandbox iframe（标准 Base64 + encodeURIComponent）
  await page.goto('/projects/teamcity/docs/master/spec.docx')
  await expect(page.locator('.file-ident')).toContainText('spec.docx')
  const iframe = page.locator('iframe.kk-frame')
  await expect(iframe).toBeVisible()
  const src = await iframe.getAttribute('src')
  expect(src).not.toBeNull()
  expect(src!.startsWith(`${KK}/onlinePreview?url=`)).toBeTruthy()
  const sandbox = await iframe.getAttribute('sandbox')
  expect(sandbox).toContain('allow-scripts')
  // 跨域 kkFileView 需要自身源（XHR/localStorage）；按配置的 KK 地址自动加入。
  expect(sandbox).toContain('allow-same-origin')
  // 校验 url 参数为标准 Base64 的绝对 raw 地址
  const encoded = src!.slice(`${KK}/onlinePreview?url=`.length)
  const b64 = decodeURIComponent(encoded)
  expect(/^[A-Za-z0-9+/]+=*$/.test(b64)).toBeTruthy()
  const decoded = Buffer.from(b64, 'base64').toString('utf8')
  expect(decoded).toBe(`${BASE}/raw/teamcity/docs/master/spec.docx`)

  // xlsx 同样走 kkFileView
  await page.goto('/projects/teamcity/docs/master/data.xlsx')
  await expect(page.locator('iframe.kk-frame')).toBeVisible()

  // PDF → pdfjs canvas 渲染
  await page.goto('/projects/teamcity/docs/master/report.pdf')
  await expect(page.locator('.pdf-viewer')).toBeVisible()
  await expect(page.locator('.pdf-viewer .empty-state')).toHaveCount(0)
  await expect(page.locator('.pdf-toolbar')).toContainText('第 1 / 1 页', { timeout: 20000 })
  const canvas = page.locator('.pdf-viewer canvas')
  await expect(canvas).toBeVisible()
  await expect.poll(async () => canvas.evaluate((el: HTMLCanvasElement) => el.width)).toBeGreaterThan(100)

  // 代码文件高亮
  await page.goto('/projects/teamcity/docs/master/code.js')
  await expect(page.locator('.code-view pre code.hljs')).toBeVisible()
  await expect(page.locator('.code-view pre code.hljs')).toContainText('function add')
  await expect(page.locator('.code-view pre code.hljs .hljs-keyword').first()).toBeVisible()

  // 纯文本
  await page.goto('/projects/teamcity/docs/master/notes.txt')
  await expect(page.locator('pre.file-text')).toContainText('这是一段纯文本说明')

  // HTML 源文件以代码视图展示（不内联渲染）
  await page.goto('/projects/teamcity/docs/master/page.html')
  await expect(page.locator('.code-view')).toBeVisible()
  await expect(page.locator('iframe')).toHaveCount(0)

  expect(errors).toEqual([])
})

test('3. 管理后台：登录、凭据、仓库 Hook、手动部署与发布验证', async ({ page }) => {
  const errors = trackErrors(page, [/Failed to load resource: the server responded with a status of 401/])

  // 未登录访问管理入口 -> 跳转登录
  await page.goto('/manage')
  await expect(page).toHaveURL(/\/manage\/login\?redirect=/)
  await expect(page.locator('.login-brand')).toHaveText('Gitage')

  // 错误密码
  await page.getByPlaceholder('请输入用户名').fill('admin')
  await page.getByPlaceholder('请输入密码').fill('wrong-password')
  await page.getByRole('button', { name: '登录', exact: true }).click()
  await expect(page.locator('.error-alert')).toContainText('用户名或密码错误')

  // 正确登录
  await page.getByPlaceholder('请输入密码').fill('admin12345')
  await page.getByRole('button', { name: '登录', exact: true }).click()
  await expect(page).toHaveURL(/\/manage\/profile$/)
  await expect(page.locator('.side-user')).toContainText('admin')
  await expect(page.locator('.side-user')).toContainText('管理员')
  await expect(page.locator('.side-nav')).toContainText('系统管理')

  // 我的凭据：平台凭据（mock 平台）
  await page.getByRole('link', { name: '我的凭据' }).click()
  await expect(page.locator('h1.page-title')).toHaveText('我的凭据')
  await page.getByRole('button', { name: '新增凭据' }).first().click()
  let dialog = page.locator('.el-dialog')
  await expect(dialog).toContainText('新增凭据')
  await dialog.getByPlaceholder('例如 https://git.example.com').fill('http://127.0.0.1:18198')
  await dialog.getByPlaceholder('便于识别的名称，如 gitea-prod').fill('e2e-platform')
  await dialog.getByPlaceholder('请输入 Token 或密码').fill('mock-pat-token')
  await dialog.getByRole('button', { name: '保存' }).click()
  await expect(page.getByText('凭据已创建')).toBeVisible()
  let credRow = page.locator('.el-table__row', { hasText: 'e2e-platform' })
  await expect(credRow).toBeVisible()
  await expect(credRow).toContainText('••••••••')
  await credRow.getByRole('button', { name: '测试' }).click()
  await expect(page.getByText('连接成功（账号 mockuser）')).toBeVisible()
  await expect(credRow).toContainText('••••••••oken')

  // 本地镜像凭据（file:// 地址，用于真实克隆部署）
  await page.getByRole('button', { name: '新增凭据' }).first().click()
  dialog = page.locator('.el-dialog')
  const mirrorURL = pathToFileURL(path.join(process.cwd(), '.run', 'mirror')).href
  await dialog.getByPlaceholder('例如 https://git.example.com').fill(mirrorURL)
  await dialog.getByPlaceholder('便于识别的名称，如 gitea-prod').fill('local-mirror')
  await dialog.getByPlaceholder('请输入 Token 或密码').fill('unused-token')
  await dialog.getByRole('button', { name: '保存' }).click()
  await expect(page.getByText('凭据已创建')).toBeVisible()
  credRow = page.locator('.el-table__row', { hasText: 'local-mirror' })
  await expect(credRow).toBeVisible()

  // 我的仓库：带 Hook 注册
  await page.getByRole('link', { name: '我的仓库' }).click()
  await expect(page.locator('h1.page-title')).toHaveText('我的仓库')
  await page.getByRole('button', { name: '新增仓库绑定' }).first().click()
  dialog = page.locator('.el-dialog')
  await dialog.locator('.el-select').first().click()
  await page.locator('.el-select-dropdown__item', { hasText: 'e2e-platform' }).click()
  // 从平台仓库远程搜索选择（空关键字加载前 20 条；输入关键字防抖后远程搜索）
  const repoFormItem = dialog.locator('.el-form-item', { hasText: '选择仓库' })
  await repoFormItem.getByText(/仅显示前 20 条匹配结果，不代表该凭据下的全部仓库/).waitFor()
  await repoFormItem.locator('.el-select').click()
  const repoPopper = page.locator('.repo-select-popper')
  await expect(repoPopper).toBeVisible()
  await expect(repoPopper.locator('.el-select-dropdown__item', { hasText: 'mockorg/mockrepo' })).toBeVisible()
  // 下拉弹层宽度受 max-width 限制，长描述单行省略且 title 保留全文
  const popperBox = await repoPopper.boundingBox()
  expect(popperBox?.width ?? 0).toBeGreaterThan(0)
  expect(popperBox?.width ?? 0).toBeLessThanOrEqual(561)
  const longRepoOption = repoPopper.locator('.el-select-dropdown__item', { hasText: 'extreme-long-repository-name' })
  await expect(longRepoOption).toBeVisible()
  const longDesc = longRepoOption.locator('.repo-option-desc')
  await expect(longDesc).toHaveAttribute('title', /超长描述用于验证下拉弹层宽度限制/)
  await expect(longRepoOption.locator('.repo-option-name')).toHaveAttribute('title', /extreme-long-repository-name/)
  expect(await longDesc.evaluate((el) => el.scrollWidth > el.clientWidth)).toBeTruthy()
  // 远程关键字搜索（300ms 防抖后请求平台 search 接口并替换选项）
  const repoFilterInput = repoFormItem.locator('.el-select input')
  await repoFilterInput.fill('ARCHIVE-KEYWORD')
  await expect(repoPopper.locator('.el-select-dropdown__item', { hasText: 'mockorg/archive-site' })).toBeVisible()
  await expect(repoPopper.locator('.el-select-dropdown__item', { hasText: 'mockorg/mockrepo' })).toHaveCount(0)
  await repoFilterInput.fill('mockrepo')
  await page.locator('.el-select-dropdown__item', { hasText: 'mockorg/mockrepo' }).click()
  await expect(dialog.getByPlaceholder('例如 teamcity')).toHaveValue('mockorg')
  await expect(dialog.getByPlaceholder('例如 docs')).toHaveValue('mockrepo')
  await expect(dialog.locator('.el-form-item', { hasText: '分支' }).locator('.el-select')).toContainText('master')
  await dialog.getByRole('button', { name: '保存' }).click()
  // Hook 已注册对话框（Secret 自动写入平台 Hook，无需手动记录）
  const secretDialog = page.locator('.el-dialog', { hasText: 'Webhook 已注册' })
  await expect(secretDialog).toBeVisible()
  const secretText = (await secretDialog.locator('code').first().textContent())?.trim() || ''
  expect(secretText).toMatch(/^[0-9a-f]{64}$/)
  await expect(secretDialog).toContainText('http://127.0.0.1:18197/hook/')
  await secretDialog.getByRole('button', { name: '关闭', exact: true }).click()
  let repoRow = page.locator('.el-table__row', { hasText: 'mockorg/mockrepo' })
  await expect(repoRow).toBeVisible()
  await expect(repoRow).toContainText('已注册')
  await expect(repoRow).toContainText('ID: 101')
  // 查看配置（来自 mock 平台 API）
  await repoRow.getByRole('button', { name: '查看配置' }).click()
  const configDialog = page.locator('.el-dialog', { hasText: 'gitage.config.json（只读）' })
  await expect(configDialog).toContainText('"type": "markdown"')
  await expect(configDialog).toContainText('Git 平台 API')
  await configDialog.getByRole('button', { name: '关闭', exact: true }).click()

  // 我的仓库：本地镜像绑定（手动部署用）
  await page.getByRole('button', { name: '新增仓库绑定' }).first().click()
  dialog = page.locator('.el-dialog')
  await dialog.locator('.el-select').first().click()
  await page.locator('.el-select-dropdown__item', { hasText: 'local-mirror' }).click()
  // 本地镜像无法通过平台 API 列出仓库，改用「手动输入」
  await dialog.getByText('手动输入', { exact: true }).click()
  await dialog.getByPlaceholder('例如 teamcity').fill('demo')
  await dialog.getByPlaceholder('例如 docs').fill('app')
  await dialog.locator('.el-checkbox', { hasText: '保存后立即在平台幂等注册 Webhook' }).click()
  await dialog.getByRole('button', { name: '保存' }).click()
  await expect(page.getByText('仓库绑定已创建')).toBeVisible()
  repoRow = page.locator('.el-table__row', { hasText: 'demo/app' })
  await expect(repoRow).toBeVisible()
  await expect(repoRow).toContainText('未注册')

  // 手动部署（更多操作菜单）
  await repoRow.getByRole('button', { name: /更多操作/ }).click()
  await page.locator('.el-dropdown-menu__item', { hasText: '手动部署' }).click()
  await expect(page.getByText(/已创建手动部署任务/)).toBeVisible()

  // 我的部署任务：等待成功
  await page.getByRole('link', { name: '我的部署任务' }).click()
  await expect(page.locator('h1.page-title')).toHaveText('我的部署任务')
  const deployRow = page.locator('.el-table__row', { hasText: 'demo/app' })
  await expect(deployRow).toBeVisible()
  await expect(async () => {
    await page.getByRole('button', { name: '刷新' }).click()
    await expect(deployRow).toContainText('成功', { timeout: 2000 })
  }).toPass({ timeout: 30000 })
  await expect(deployRow).toContainText('手动')

  // 公开站点验证发布结果
  await page.goto('/projects/demo/app/master/')
  await expect(page.locator('.markdown-body h1')).toHaveText('演示应用')
  await expect(page.locator('.markdown-body')).toContainText('来自本地镜像仓库')
  // 首页也出现新项目
  await page.goto('/')
  await expect(page.locator('a.repo-link', { hasText: 'demo/app' })).toBeVisible()

  expect(errors).toEqual([])
})

test('4. 系统管理、审计、响应式与错误页', async ({ page }) => {
  const errors = trackErrors(page)
  await loginAdmin(page)

  // 用户管理：创建与编辑
  await page.getByRole('link', { name: '用户管理' }).click()
  await expect(page.locator('h1.page-title')).toHaveText('用户管理')
  await page.getByRole('button', { name: '新增用户' }).click()
  let dialog = page.locator('.el-dialog:visible')
  await dialog.getByPlaceholder('2-64 位字母数字及 . _ - @').fill('e2euser')
  await dialog.getByPlaceholder('至少 8 位').fill('password1')
  const formItems = dialog.locator('.el-form-item')
  await formItems.filter({ hasText: '显示名称' }).locator('input').fill('E2E User')
  await formItems.filter({ hasText: '邮箱' }).locator('input').fill('e2e@example.com')
  await dialog.getByRole('button', { name: '创建' }).click()
  await expect(page.getByText('用户已创建')).toBeVisible()
  const userRow = page.locator('.el-table__row', { hasText: 'e2euser' })
  await expect(userRow).toBeVisible()
  await expect(userRow).toContainText('普通用户')
  // 编辑显示名
  await userRow.getByRole('button', { name: '编辑' }).click()
  dialog = page.locator('.el-dialog:visible')
  await dialog.locator('.el-form-item', { hasText: '显示名称' }).locator('input').fill('E2E User Edited')
  await dialog.getByRole('button', { name: '保存' }).click()
  await expect(page.getByText('用户已更新')).toBeVisible()
  await expect(page.locator('.el-table__row', { hasText: 'e2euser' })).toContainText('E2E User Edited')

  // 系统设置：运行期配置与外部身份认证（只读运行状态移至系统状态页）
  await page.getByRole('link', { name: '系统设置' }).click()
  await expect(page).toHaveURL(/\/manage\/system\/settings$/)
  await expect(page.locator('h1.page-title')).toHaveText('系统设置')
  await expect(page).toHaveTitle(/系统设置 · 管理 · Gitage/)
  await expect(page.locator('.admin-section', { hasText: '安全与认证' })).toHaveCount(0)
  await expect(page.locator('.admin-section', { hasText: '外部身份认证' })).toBeVisible()
  await expect(page.getByText('密钥类字段为只写')).toBeVisible()
  const siteNameInput = page.locator('.el-form-item', { hasText: '站点名称' }).locator('input')
  await siteNameInput.fill('Gitage E2E 站点')
  await page.getByRole('button', { name: '保存站点与访问配置' }).click()
  await expect(page.getByText('运行期配置已保存')).toBeVisible()
  // 站点名称生效（首页不再展示顶部标题，通过 meta 接口确认运行期配置已写入）
  const metaResp = await page.request.get(`${BASE}/api/v1/meta`)
  expect(metaResp.status()).toBe(200)
  expect((await metaResp.json()).name).toBe('Gitage E2E 站点')
  await page.goto('/')
  await expect(page.locator('.app-header .brand')).toHaveText('Gitage E2E 站点')
  await expect(page.locator('h1.page-title')).toHaveCount(0)

  // 旧路径 /manage/system/config 重定向到系统设置
  await page.goto('/manage/system/config')
  await expect(page).toHaveURL(/\/manage\/system\/settings$/)
  await expect(page.locator('h1.page-title')).toHaveText('系统设置')

  // 系统状态：健康、进程、分维度资源占用与缓存重建
  await page.locator('.side-nav').getByRole('link', { name: '系统状态' }).click()
  await expect(page).toHaveURL(/\/manage\/system\/status$/)
  await expect(page.locator('h1.page-title')).toHaveText('系统状态')
  await expect(page).toHaveTitle(/系统状态 · 管理 · Gitage/)
  const healthSection = page.locator('.admin-section', { hasText: '健康状态' })
  await expect(healthSection).toContainText('ok')
  await expect(healthSection).toContainText('进程资源')
  await expect(healthSection).toContainText('CPU 使用率')
  // 运行参数、路径、安全与认证、部署/日志信息在系统状态页展示
  await expect(page.locator('.admin-section', { hasText: '站点与服务' })).toContainText('监听地址')
  await expect(page.locator('.admin-section', { hasText: '路径（只读）' })).toContainText('SQLite 数据库')
  await expect(page.locator('.admin-section', { hasText: '安全与认证' })).toContainText('已配置')
  await expect(page.locator('.admin-section', { hasText: '部署与文件元信息' })).toContainText('file_info.mode')
  const usageSection = page.locator('.admin-section', { hasText: '本地数据占用' })
  await expect(usageSection).toContainText('本程序运行数据合计')
  await expect(usageSection.locator('.total-value')).toHaveText(/\d+(\.\d+)?\s*(B|KB|MB|GB)/)
  await expect(usageSection.locator('.breakdown-table tbody tr')).toHaveCount(6)
  for (const label of ['项目内容', '发布暂存', '仓库检出缓存', '日志', '数据库', '其他数据']) {
    await expect(usageSection.locator('.breakdown-table')).toContainText(label)
  }
  await expect(usageSection.locator('.breakdown-table')).toContainText('缓存 · 可重建')
  await expect(usageSection).toContainText('文件系统')
  await page.getByRole('button', { name: '重建缓存与元信息索引' }).click()
  await expect(page.getByText(/缓存已重建/)).toBeVisible({ timeout: 15000 })

  // 返回管理：审计日志
  await page.goto('/manage/system/audit-logs')
  await expect(page.locator('h1.page-title')).toHaveText('审计日志')
  const auditTable = page.locator('.el-table')
  await expect(auditTable).toContainText('auth.login')
  await expect(auditTable).toContainText('user.create')
  await expect(auditTable).toContainText('deploy.success')
  await expect(auditTable).toContainText('credential.create')
  // 按操作筛选
  await page.locator('.inline-form .el-select').first().click()
  await page.locator('.el-select-dropdown__item', { hasText: 'auth.login' }).click()
  await expect(page.locator('.el-table__row').first()).toContainText('auth.login')

  // 退出登录
  await page.getByRole('button', { name: '退出登录' }).click()
  await expect(page).toHaveURL(/\/manage\/login$/)

  // 移动端响应式与公开 404
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/projects/teamcity/docs/master/')
  await expect(page.locator('.markdown-body h1')).toHaveText('项目文档')
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
  expect(overflow).toBeLessThanOrEqual(1)
  await expect(page.locator('.menu-toggle')).toBeVisible()
  await page.locator('.menu-toggle').click()
  await expect(page.locator('#primary-nav a', { hasText: '项目' })).toBeVisible()

  await page.goto('/no-such-page-here')
  await expect(page.locator('h1.page-title')).toHaveText('页面不存在')
  await expect(page.getByRole('link', { name: '返回首页' })).toBeVisible()

  // 旧 API 退役返回 JSON 404
  const legacy = await page.request.get(`${BASE}/api/tokens/`)
  expect(legacy.status()).toBe(404)
  const legacyBody = await legacy.json()
  expect(legacyBody.error.code).toBe('NOT_FOUND')

  expect(errors).toEqual([])
})
