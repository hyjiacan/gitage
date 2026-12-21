import { test, expect, type Page } from '@playwright/test'

const BASE = 'http://127.0.0.1:18197'

async function disableAutoOnboarding(page: Page) {
  await page.addInitScript(() => {
    try {
      localStorage.setItem('gitage.onboarding.disableAuto', '1')
    } catch {
      // ignore
    }
  })
}

async function loginAdmin(page: Page, username = 'admin', password = 'admin12345') {
  await page.goto('/manage/login')
  await page.getByPlaceholder('请输入用户名').fill(username)
  await page.getByPlaceholder('请输入密码').fill(password)
  await page.getByRole('button', { name: '登录', exact: true }).click()
  await expect(page).toHaveURL(/\/manage\/profile$/)
}

async function expectNoHorizontalOverflow(page: Page, label: string) {
  const metrics = await page.evaluate(() => ({
    docScroll: document.documentElement.scrollWidth,
    docClient: document.documentElement.clientWidth,
    bodyScroll: document.body.scrollWidth,
    bodyClient: document.body.clientWidth,
  }))
  expect(metrics.docScroll, `${label} document scrollWidth ${metrics.docScroll} > clientWidth ${metrics.docClient}`).toBeLessThanOrEqual(
    metrics.docClient + 1,
  )
  expect(metrics.bodyScroll, `${label} body scrollWidth ${metrics.bodyScroll} > clientWidth ${metrics.bodyClient}`).toBeLessThanOrEqual(
    metrics.bodyClient + 1,
  )
}

test.describe.configure({ mode: 'serial' })

test('A5 首次使用引导：自动展示、可跳过、可重新打开', async ({ page }) => {
  await page.goto('/')
  const dialog = page.locator('.el-dialog.onboarding-dialog')
  await expect(dialog).toBeVisible({ timeout: 8000 })
  await expect(dialog).toContainText('公开站点使用引导')
  await expect(dialog).toContainText('第 1 / 4 步')
  await dialog.getByRole('button', { name: '下一步' }).click()
  await expect(dialog).toContainText('第 2 / 4 步')
  await dialog.getByRole('button', { name: '上一步' }).click()
  await expect(dialog).toContainText('第 1 / 4 步')
  await dialog.getByRole('button', { name: '下一步' }).click()
  await dialog.getByRole('button', { name: '下一步' }).click()
  await dialog.getByRole('button', { name: '下一步' }).click()
  await expect(dialog).toContainText('第 4 / 4 步')
  await dialog.getByRole('button', { name: '完成' }).click()
  await expect(dialog).toBeHidden()
  // 二次访问不再自动弹出
  await page.reload()
  await page.waitForTimeout(700)
  await expect(page.locator('.el-dialog.onboarding-dialog')).toBeHidden()
  // 随时可从头部入口重新打开
  await page.locator('.app-header').getByRole('button', { name: /使用引导/ }).click()
  await expect(page.locator('.el-dialog.onboarding-dialog')).toBeVisible()
  await page.locator('.el-dialog.onboarding-dialog').getByRole('button', { name: '跳过引导' }).click()
  await expect(page.locator('.el-dialog.onboarding-dialog')).toBeHidden()
})

test('A1 超长文件名与超长内容不产生横向溢出（桌面与窄屏）', async ({ page }) => {
  await disableAutoOnboarding(page)
  const errors: string[] = []
  page.on('pageerror', (e) => errors.push(e.message))
  await page.goto('/projects/teamcity/docs/master/')
  await expect(page.locator('.markdown-body h1')).toHaveText('项目文档')
  const longWord = 'LONG_' + 'x'.repeat(260) + '_END'
  const longName = '超长文件名_' + 'very-long-segment-'.repeat(20) + '.md'
  await page.evaluate(
    ({ longWord, longName }) => {
      const brand = document.querySelector('.app-header .brand')
      if (brand) brand.textContent = longName
      const repoName = document.querySelector('.branch-ident .repo-name.strong')
      if (repoName) repoName.textContent = longName
      const branchTag = document.querySelector('.branch-ident .branch-tag')
      if (branchTag) branchTag.textContent = 'feature/' + 'branch-'.repeat(30)
      const commit = document.querySelector('.branch-meta .commit-msg')
      if (commit) commit.textContent = longWord
      const md = document.querySelector('.markdown-body')
      if (md) {
        const p = document.createElement('p')
        p.textContent = longWord
        md.appendChild(p)
        const link = document.createElement('a')
        link.href = '#'
        link.textContent = 'https://example.com/' + 'path/'.repeat(120)
        const p2 = document.createElement('p')
        p2.appendChild(link)
        md.appendChild(p2)
        const wrap = document.createElement('div')
        wrap.className = 'table-scroll'
        const table = document.createElement('table')
        const tr = document.createElement('tr')
        const td = document.createElement('td')
        td.textContent = longName
        tr.appendChild(td)
        table.appendChild(tr)
        wrap.appendChild(table)
        md.appendChild(wrap)
        const pre = document.createElement('pre')
        const code = document.createElement('code')
        code.textContent = 'const s = "' + longWord + '";'
        pre.appendChild(code)
        md.appendChild(pre)
      }
    },
    { longWord, longName },
  )
  await expectNoHorizontalOverflow(page, '文档页桌面')

  // 目录浏览：注入超长文件名与提交信息
  await page.goto('/projects/teamcity/docs/master/?view=dir')
  await expect(page.locator('.explorer-table')).toBeVisible()
  await page.evaluate(
    ({ longName, longWord }) => {
      const name = document.querySelector('.explorer-table .name-text')
      if (name) name.textContent = longName
      const msg = document.querySelector('.explorer-table .msg-text')
      if (msg) msg.textContent = longWord
    },
    { longName, longWord },
  )
  await expectNoHorizontalOverflow(page, '目录浏览桌面')

  // 最近更新抽屉（A3 宽度加倍）与长文本
  await page.getByRole('button', { name: '最近更新' }).click()
  const drawer = page.locator('.el-drawer')
  await expect(drawer).toBeVisible()
  const width = await drawer.evaluate((el) => el.getBoundingClientRect().width)
  expect(width).toBeGreaterThan(600)
  expect(width).toBeLessThanOrEqual(881)
  await expect(page.locator('.recent-item').first()).toBeVisible()
  await page.evaluate(({ longName, longWord }) => {
    const name = document.querySelector('.recent-name')
    if (name) name.textContent = longName
    const msg = document.querySelector('.recent-msg')
    if (msg) msg.textContent = longWord
  }, { longName, longWord })
  await expectNoHorizontalOverflow(page, '最近更新抽屉桌面')
  await page.keyboard.press('Escape')

  // 窄屏（移动端）同样无横向溢出
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/projects/teamcity/docs/master/')
  await expect(page.locator('.markdown-body h1')).toHaveText('项目文档')
  await page.evaluate(
    ({ longWord }) => {
      const md = document.querySelector('.markdown-body')
      if (md) {
        const p = document.createElement('p')
        p.textContent = longWord
        md.appendChild(p)
      }
    },
    { longWord },
  )
  await expectNoHorizontalOverflow(page, '文档页窄屏')
  await page.goto('/projects/teamcity/docs/master/?view=dir')
  await expect(page.locator('.explorer-table')).toBeVisible()
  await page.evaluate(
    ({ longName }) => {
      const name = document.querySelector('.explorer-table .name-text')
      if (name) name.textContent = longName
    },
    { longName },
  )
  await expectNoHorizontalOverflow(page, '目录浏览窄屏')
  expect(errors).toEqual([])
})

test('A2 下载开关：默认禁止，管理员开启后恢复下载并持久化', async ({ page }) => {
  await disableAutoOnboarding(page)
  // 默认禁止：公开页无下载入口，直接请求 /raw?...download 返回 403
  await page.goto('/projects/teamcity/docs/master/guide.md')
  await expect(page.locator('.markdown-body h1')).toHaveText('使用指南')
  await expect(page.getByRole('link', { name: '下载', exact: true })).toHaveCount(0)
  const resp = await page.request.get(`${BASE}/raw/teamcity/docs/master/guide.md?download=1`)
  expect(resp.status()).toBe(403)

  await loginAdmin(page)
  await page.getByRole('link', { name: '系统设置' }).click()
  const section = page.locator('.admin-section', { hasText: '允许下载文件' })
  const sw = section.locator('.el-form-item', { hasText: '允许下载文件' }).locator('.el-switch')
  await expect(sw).not.toHaveClass(/is-checked/)
  await sw.click()
  await expect(sw).toHaveClass(/is-checked/)
  await section.getByRole('button', { name: '保存站点与访问配置' }).click()
  await expect(page.getByText('运行期配置已保存')).toBeVisible()

  await page.goto('/projects/teamcity/docs/master/guide.md')
  await expect(page.locator('.markdown-body h1')).toHaveText('使用指南')
  await expect(page.getByRole('link', { name: '下载', exact: true })).toHaveAttribute('href', '/raw/teamcity/docs/master/guide.md?download=1')
  const resp2 = await page.request.get(`${BASE}/raw/teamcity/docs/master/guide.md?download=1`)
  expect(resp2.status()).toBe(200)
  expect(resp2.headers()['content-disposition']).toContain('attachment')

  // 恢复默认关闭，避免影响后续用例
  await page.goto('/manage/system/settings')
  const sw2 = page.locator('.admin-section', { hasText: '允许下载文件' }).locator('.el-form-item', { hasText: '允许下载文件' }).locator('.el-switch')
  await expect(sw2).toHaveClass(/is-checked/)
  await sw2.click()
  await expect(sw2).not.toHaveClass(/is-checked/)
  await page.locator('.admin-section', { hasText: '允许下载文件' }).getByRole('button', { name: '保存站点与访问配置' }).click()
  await expect(page.getByText('运行期配置已保存')).toBeVisible()
})
