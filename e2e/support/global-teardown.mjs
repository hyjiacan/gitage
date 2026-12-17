import fs from 'node:fs'
import path from 'node:path'
import { execFileSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const runDir = path.resolve(__dirname, '..', '.run')

function killPid(pid) {
  if (!pid) return
  if (process.platform === 'win32') {
    try {
      execFileSync('taskkill', ['/PID', String(pid), '/T', '/F'], { stdio: 'ignore' })
    } catch {}
  } else {
    try {
      process.kill(pid, 'SIGTERM')
    } catch {}
  }
}

export default async function globalTeardown() {
  try {
    const pids = JSON.parse(fs.readFileSync(path.join(runDir, 'pids.json'), 'utf8'))
    killPid(pids.gitagePid)
    killPid(pids.servicesPid)
  } catch {
    // nothing to clean
  }
  await new Promise((r) => setTimeout(r, 300))
}
