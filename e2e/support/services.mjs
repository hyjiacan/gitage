// Long-running E2E services: mock Git platform (18198), mock kkFileView (18199), and the gitage binary (18197).
import fs from 'node:fs'
import http from 'node:http'
import path from 'node:path'
import { spawn } from 'node:child_process'
import { fileURLToPath } from 'node:url'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const e2eRoot = path.resolve(__dirname, '..')
const runDir = path.join(e2eRoot, '.run')

const state = { hookURL: '', hookSecret: '', hookID: '' }
const json = (res, status, body) => {
  res.writeHead(status, { 'Content-Type': 'application/json' })
  res.end(JSON.stringify(body))
}

const platformServer = http.createServer((req, res) => {
  const url = new URL(req.url, 'http://127.0.0.1:18198')
  const chunks = []
  req.on('data', (c) => chunks.push(c))
  req.on('end', () => {
    const bodyRaw = Buffer.concat(chunks).toString('utf8')
    const p = url.pathname
    if (req.method === 'GET' && p === '/api/v1/user') {
      if (req.headers.authorization !== 'token mock-pat-token') return json(res, 401, { message: 'bad token' })
      return json(res, 200, { id: 1, login: 'mockuser', username: 'mockuser' })
    }
    if (req.method === 'GET' && (p === '/api/v1/user/repos' || p === '/api/v1/repos/search')) {
      if (req.headers.authorization !== 'token mock-pat-token') return json(res, 401, { message: 'bad token' })
      const repos = [
        {
          id: 1,
          full_name: 'mockorg/mockrepo',
          name: 'mockrepo',
          owner: { login: 'mockorg', username: 'mockorg' },
          private: true,
          default_branch: 'master',
          description: 'Mock platform repository',
          html_url: 'http://127.0.0.1:18198/mockorg/mockrepo',
        },
        {
          id: 2,
          full_name: 'mockorg/site',
          name: 'site',
          owner: { login: 'mockorg', username: 'mockorg' },
          private: false,
          default_branch: 'main',
          description: 'Mock static site',
          html_url: 'http://127.0.0.1:18198/mockorg/site',
        },
        {
          id: 3,
          full_name: 'mockorg/extreme-long-repository-name-for-dropdown-width-and-ellipsis-check',
          name: 'extreme-long-repository-name-for-dropdown-width-and-ellipsis-check',
          owner: { login: 'mockorg', username: 'mockorg' },
          private: true,
          default_branch: 'main',
          description:
            '超长描述用于验证下拉弹层宽度限制与单行省略：这是一个非常非常长的仓库描述，包含大量中文说明以及很长的英文段落，目的在于确保仓库绑定对话框中的仓库选择下拉不会被过长的 description 文本撑宽，同时仓库全名仍然保持可见，悬停时可以通过 title 查看完整描述内容。',
          html_url: 'http://127.0.0.1:18198/mockorg/extreme-long-repository-name-for-dropdown-width-and-ellipsis-check',
        },
        {
          id: 4,
          full_name: 'mockorg/archive-site',
          name: 'archive-site',
          owner: { login: 'mockorg', username: 'mockorg' },
          private: false,
          default_branch: 'main',
          description: 'Legacy 归档站点（archive-keyword 用于关键字搜索验证）',
          html_url: 'http://127.0.0.1:18198/mockorg/archive-site',
        },
        {
          id: 5,
          full_name: 'mockorg/docs',
          name: 'docs',
          owner: { login: 'mockorg', username: 'mockorg' },
          private: true,
          default_branch: 'main',
          description: '内部文档仓库',
          html_url: 'http://127.0.0.1:18198/mockorg/docs',
        },
        {
          id: 6,
          full_name: 'mockorg/tools',
          name: 'tools',
          owner: { login: 'mockorg', username: 'mockorg' },
          private: false,
          default_branch: 'master',
          description: '',
          html_url: 'http://127.0.0.1:18198/mockorg/tools',
        },
      ]
      if (p === '/api/v1/repos/search') {
        const q = (url.searchParams.get('q') || '').trim().toLowerCase()
        const matched = q
          ? repos.filter((r) =>
              [r.full_name, r.name, r.description].some((v) => (v || '').toLowerCase().includes(q)),
            )
          : repos
        return json(res, 200, { ok: true, data: matched.slice(0, 20) })
      }
      res.setHeader('X-Total-Count', String(repos.length))
      return json(res, 200, repos.slice(0, 20))
    }
    if (req.method === 'GET' && p === '/api/v1/repos/mockorg/mockrepo/branches') {
      if (req.headers.authorization !== 'token mock-pat-token') return json(res, 401, { message: 'bad token' })
      res.setHeader('X-Total-Count', '2')
      return json(res, 200, [
        { name: 'master', default: true },
        { name: 'feature/x', default: false },
      ])
    }
    if (req.method === 'GET' && /^\/api\/v1\/repos\/[^/]+\/[^/]+\/hooks$/.test(p)) {
      if (!state.hookURL) return json(res, 200, [])
      return json(res, 200, [{ id: 101, config: { url: state.hookURL }, events: ['push', 'create'], active: true }])
    }
    if (req.method === 'POST' && /^\/api\/v1\/repos\/[^/]+\/[^/]+\/hooks$/.test(p)) {
      try {
        const body = JSON.parse(bodyRaw)
        state.hookID = '101'
        state.hookURL = body.config?.url || ''
        state.hookSecret = body.config?.secret || ''
        return json(res, 201, { id: 101 })
      } catch {
        return json(res, 400, { message: 'bad body' })
      }
    }
    if (req.method === 'PATCH' && /^\/api\/v1\/repos\/[^/]+\/[^/]+\/hooks\/[^/]+$/.test(p)) {
      try {
        const body = JSON.parse(bodyRaw)
        state.hookURL = body.config?.url || state.hookURL
        state.hookSecret = body.config?.secret || state.hookSecret
        return json(res, 200, { id: 101 })
      } catch {
        return json(res, 400, { message: 'bad body' })
      }
    }
    if (req.method === 'DELETE' && /^\/api\/v1\/repos\/[^/]+\/[^/]+\/hooks\/[^/]+$/.test(p)) {
      state.hookURL = ''
      state.hookSecret = ''
      res.writeHead(204)
      return res.end()
    }
    if (req.method === 'GET' && p.endsWith('/contents/gitage.config.json')) {
      return json(res, 200, {
        encoding: 'base64',
        content: Buffer.from(JSON.stringify({ type: 'markdown', path: 'docs' })).toString('base64'),
      })
    }
    return json(res, 404, { message: 'mock platform: not found ' + p })
  })
})

const kkServer = http.createServer((req, res) => {
  res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' })
  res.end('<!doctype html><html><body><h1>KK Mock Preview</h1><p>mock kkFileView</p></body></html>')
})

function listen(server, port) {
  return new Promise((resolve, reject) => {
    server.once('error', reject)
    server.listen(port, '127.0.0.1', resolve)
  })
}

async function main() {
  await listen(platformServer, 18198)
  await listen(kkServer, 18199)
  const exeName = process.platform === 'win32' ? 'gitage.exe' : 'gitage'
  const bin = path.join(runDir, exeName)
  const logFd = fs.openSync(path.join(runDir, 'server.log'), 'a')
  const child = spawn(bin, ['--config', path.join(runDir, 'config.yaml')], {
    cwd: runDir,
    stdio: ['ignore', logFd, logFd],
    env: { ...process.env },
  })
  fs.writeFileSync(path.join(runDir, 'pids.json'), JSON.stringify({ servicesPid: process.pid, gitagePid: child.pid }))

  const shutdown = () => {
    try {
      child.kill()
    } catch {}
    platformServer.close()
    kkServer.close()
    setTimeout(() => process.exit(0), 200)
  }
  process.on('SIGTERM', shutdown)
  process.on('SIGINT', shutdown)
  child.on('exit', () => {
    platformServer.close()
    kkServer.close()
    process.exit(0)
  })
}

main().catch((err) => {
  console.error('services failed:', err)
  process.exit(1)
})
