// Prepare deterministic E2E fixtures under e2e/.run and build the Go binary with embedded frontend.
import fs from 'node:fs'
import path from 'node:path'
import { execFileSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
export const e2eRoot = path.resolve(__dirname, '..')
export const repoRoot = path.resolve(e2eRoot, '..')
export const runDir = path.join(e2eRoot, '.run')

function write(rel, content) {
  const p = path.join(runDir, rel)
  fs.mkdirSync(path.dirname(p), { recursive: true })
  fs.writeFileSync(p, content)
}

function git(cwd, args, extraEnv = {}) {
  execFileSync('git', args, {
    cwd,
    env: {
      ...process.env,
      GIT_TERMINAL_PROMPT: '0',
      GIT_AUTHOR_NAME: 'Alice Zhang',
      GIT_AUTHOR_EMAIL: 'alice@example.com',
      GIT_COMMITTER_NAME: 'Alice Zhang',
      GIT_COMMITTER_EMAIL: 'alice@example.com',
      ...extraEnv,
    },
    stdio: 'pipe',
  })
}

function copyDir(src, dst) {
  fs.mkdirSync(dst, { recursive: true })
  for (const entry of fs.readdirSync(src, { withFileTypes: true })) {
    const s = path.join(src, entry.name)
    const d = path.join(dst, entry.name)
    if (entry.isDirectory()) copyDir(s, d)
    else fs.copyFileSync(s, d)
  }
}

// Minimal valid one-page PDF with computed xref offsets.
function buildMinimalPDF() {
  const objects = [
    '<< /Type /Catalog /Pages 2 0 R >>',
    '<< /Type /Pages /Kids [3 0 R] /Count 1 >>',
    '<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 200] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>',
    null, // stream object filled later
    '<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>',
  ]
  const stream = 'BT /F1 18 Tf 40 110 Td (Gitage PDF Preview) Tj ET'
  objects[3] = `<< /Length ${Buffer.byteLength(stream)} >>\nstream\n${stream}\nendstream`
  let pdf = '%PDF-1.4\n'
  const offsets = [0]
  objects.forEach((body, i) => {
    offsets.push(Buffer.byteLength(pdf))
    pdf += `${i + 1} 0 obj\n${body}\nendobj\n`
  })
  const xrefOffset = Buffer.byteLength(pdf)
  pdf += `xref\n0 ${objects.length + 1}\n0000000000 65535 f \n`
  for (let i = 1; i <= objects.length; i++) {
    pdf += `${String(offsets[i]).padStart(10, '0')} 00000 n \n`
  }
  pdf += `trailer\n<< /Size ${objects.length + 1} /Root 1 0 R >>\nstartxref\n${xrefOffset}\n%%EOF\n`
  return Buffer.from(pdf, 'latin1')
}

export function prepare({ build = true } = {}) {
  fs.rmSync(runDir, { recursive: true, force: true })
  fs.mkdirSync(runDir, { recursive: true })

  const now = new Date().toISOString()
  const pushMeta = {
    gitage_platform: 'gitea',
    ref: 'refs/heads/master',
    before: '0000000000000000000000000000000000000000',
    after: '1111111111111111111111111111111111111111',
    commits: [{ id: '1111111', message: 'fix typo in guide', url: 'https://git.example.com/teamcity/docs/commit/1111111', author: { name: 'Alice Zhang', email: 'alice@example.com', username: 'alice' }, timestamp: now }],
    head_commit: { id: '1111111', message: 'fix typo in guide', author: { name: 'Alice Zhang', email: 'alice@example.com', username: 'alice' }, timestamp: now },
    repository: {
      id: 1,
      name: 'docs',
      full_name: 'teamcity/docs',
      description: '团队文档站点（E2E 测试数据）',
      html_url: 'https://git.example.com/teamcity/docs',
      clone_url: 'https://git.example.com/teamcity/docs.git',
      updated_at: now,
      pushed_at: now,
      default_branch: 'master',
      owner: { id: 1, login: 'teamcity', username: 'teamcity', full_name: 'TeamCity' },
    },
    pusher: { login: 'alice', username: 'alice', full_name: 'Alice Zhang', email: 'alice@example.com' },
    sender: { login: 'alice', username: 'alice', full_name: 'Alice Zhang', email: 'alice@example.com' },
  }

  const docsFiles = {
    'gitage.config.json': JSON.stringify({ type: 'markdown', path: 'docs', branch: 'master', tag: false, ignore: ['*.tmp'] }, null, 2),
    'docs/index.md': [
      '# 项目文档',
      '',
      '欢迎使用 **Gitage** 文档站点。本页用于 E2E 验证 Markdown 渲染、目录树与 TOC。',
      '',
      '![站点图示](image.png)',
      '',
      '## 快速开始',
      '',
      '1. 在管理后台添加平台凭据',
      '2. 绑定仓库并注册 Webhook',
      '3. 推送代码触发自动部署',
      '',
      '更多内容见 [使用指南](guide.md)。',
      '',
      '## 功能特性',
      '',
      '| 特性 | 说明 |',
      '| --- | --- |',
      '| 自动部署 | Webhook 触发 |',
      '| 文档预览 | Markdown / PDF / Office |',
      '',
      '```js',
      'const hello = (name) => `Hello, ${name}`',
      'console.log(hello("Gitage"))',
      '```',
      '',
      '## 流程图',
      '',
      '```mermaid',
      'graph TD',
      '  A[推送代码] --> B[Webhook 验签]',
      '  B --> C[部署队列]',
      '  C --> D[原子发布]',
      '```',
      '',
    ].join('\n'),
    'docs/guide.md': '# 使用指南\n\n这是使用指南正文，已修正拼写错误。\n\n## 步骤\n\n- 第一步\n- 第二步\n',
    'docs/sub/page.md': '# 子页面\n\n这是子目录中的文档页面。\n',
    'docs/中文 文件.md': '# 中文文件\n\n中文文件名与内容的渲染验证。\n',
    'docs/notes.txt': '这是一段纯文本说明。\n第二行内容。\n',
    'docs/code.js': 'function add(a, b) {\n  return a + b\n}\nconsole.log(add(1, 2))\n',
    'docs/page.html': '<!doctype html><html><body><h1>HTML 示例</h1></body></html>\n',
    'docs/image.png': Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==', 'base64'),
    'docs/report.pdf': buildMinimalPDF(),
    'docs/spec.docx': Buffer.from('PK\x03\x04dummy docx content'),
    'docs/data.xlsx': Buffer.from('PK\x03\x04dummy xlsx content'),
    'docs/ignored.tmp': 'should not be deployed',
  }

  // 1. Projects fixture: teamcity/docs/master with git worktree for lazy metadata.
  const worktree = path.join(runDir, 'repos', 'teamcity', 'docs', 'master')
  fs.mkdirSync(worktree, { recursive: true })
  git(worktree, ['init', '-b', 'master'])
  git(worktree, ['config', 'user.name', 'Alice Zhang'])
  git(worktree, ['config', 'user.email', 'alice@example.com'])
  for (const [rel, content] of Object.entries(docsFiles)) {
    const p = path.join(worktree, rel)
    fs.mkdirSync(path.dirname(p), { recursive: true })
    if (rel === 'docs/guide.md') {
      fs.writeFileSync(p, 'ds/guide.md 初始版本，存在错别字。\n'.replace('ds/guide.md ', '# 使用指南\n\n'))
    } else {
      fs.writeFileSync(p, content)
    }
  }
  const tenDaysAgo = new Date(Date.now() - 10 * 24 * 3600 * 1000).toISOString()
  git(worktree, ['add', '-A'])
  git(worktree, ['commit', '-m', 'initial docs import'], { GIT_AUTHOR_DATE: tenDaysAgo, GIT_COMMITTER_DATE: tenDaysAgo })
  fs.writeFileSync(path.join(worktree, 'docs/guide.md'), docsFiles['docs/guide.md'])
  const earlier = new Date(Date.now() - 3 * 3600 * 1000).toISOString()
  git(worktree, ['add', '-A'])
  git(worktree, ['commit', '-m', 'fix typo in guide'], { GIT_AUTHOR_DATE: earlier, GIT_COMMITTER_DATE: earlier })

  const projectMaster = path.join(runDir, 'projects', 'teamcity', 'docs', 'master')
  copyDir(worktree, projectMaster)
  fs.rmSync(path.join(projectMaster, '.git'), { recursive: true, force: true })
  // Simulates deploy-time ignore rule: *.tmp is excluded from the deployed artifact.
  fs.rmSync(path.join(projectMaster, 'docs', 'ignored.tmp'), { force: true })
  write('projects/teamcity/docs/master/gitage.push.json', JSON.stringify(pushMeta, null, 2))

  // Feature branch fixture (branchKey feature%2Fx).
  const pushFeature = JSON.parse(JSON.stringify(pushMeta))
  pushFeature.repository.updated_at = new Date(Date.now() - 86400 * 1000).toISOString()
  pushFeature.head_commit.message = 'feature branch initial'
  write('projects/teamcity/docs/feature%2Fx/gitage.config.json', JSON.stringify({ type: 'markdown', path: 'docs' }))
  write('projects/teamcity/docs/feature%2Fx/docs/index.md', '# 特性分支文档\n\n这是 `feature/x` 分支的首页。\n')
  write('projects/teamcity/docs/feature%2Fx/gitage.push.json', JSON.stringify(pushFeature, null, 2))

  // 2. Local mirror for successful manual deploy E2E.
  const mirrorBase = path.join(runDir, 'mirror')
  const mirrorBare = path.join(mirrorBase, 'demo', 'app.git')
  fs.mkdirSync(mirrorBare, { recursive: true })
  git(mirrorBare, ['init', '--bare'])
  const mirrorWork = path.join(runDir, 'mirror-work')
  fs.mkdirSync(mirrorWork, { recursive: true })
  git(mirrorWork, ['init', '-b', 'master'])
  git(mirrorWork, ['config', 'user.name', 'Bob Builder'])
  git(mirrorWork, ['config', 'user.email', 'bob@example.com'])
  fs.writeFileSync(path.join(mirrorWork, 'gitage.config.json'), JSON.stringify({ type: 'markdown', path: 'docs' }))
  fs.mkdirSync(path.join(mirrorWork, 'docs'), { recursive: true })
  fs.writeFileSync(path.join(mirrorWork, 'docs', 'index.md'), '# 演示应用\n\n这是通过手动部署发布的内容。\n\n## 部署完成\n\n来自本地镜像仓库。\n')
  git(mirrorWork, ['add', '-A'])
  git(mirrorWork, ['commit', '-m', 'initial demo app'])
  git(mirrorWork, ['remote', 'add', 'origin', mirrorBare])
  git(mirrorWork, ['push', 'origin', 'master'])
  fs.rmSync(mirrorWork, { recursive: true, force: true })

  // 3. Runtime config.
  fs.writeFileSync(
    path.join(runDir, 'config.yaml'),
    `site:
  name: Gitage E2E
  description: 端到端测试站点
server:
  host: 127.0.0.1
  port: 18197
  public_url: http://127.0.0.1:18197
paths:
  project_root: projects
  checkout_root: repos
  log_dir: logs
  data_dir: data
security:
  master_key: e2e-master-key-for-tests
  cookie_secure: false
  session_ttl_hours: 24
preview:
  kkfileview_url: http://127.0.0.1:18199
file_info:
  mode: lazy
deploy:
  max_concurrent: 2
`,
  )

  if (build) {
    const exeName = process.platform === 'win32' ? 'gitage.exe' : 'gitage'
    const outBin = path.join(runDir, exeName)
    execFileSync('go', ['build', '-o', outBin, './cmd/gitage'], { cwd: repoRoot, stdio: 'inherit' })
    execFileSync(outBin, ['init-admin', '--config', path.join(runDir, 'config.yaml'), '--username', 'admin', '--password', 'admin12345'], {
      cwd: runDir,
      stdio: 'inherit',
    })
  }
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  prepare()
  console.log('E2E fixtures prepared in', runDir)
}
