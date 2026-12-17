import fs from 'node:fs'
import path from 'node:path'
import { spawn } from 'node:child_process'
import { fileURLToPath } from 'node:url'
import { runDir } from './prepare.mjs'

const __dirname = path.dirname(fileURLToPath(import.meta.url))

async function waitFor(url, timeoutMs = 20000) {
  const start = Date.now()
  while (Date.now() - start < timeoutMs) {
    try {
      const res = await fetch(url)
      if (res.ok) return
    } catch {
      // retry
    }
    await new Promise((r) => setTimeout(r, 250))
  }
  throw new Error('timeout waiting for ' + url)
}

export default async function globalSetup() {
  const services = spawn(process.execPath, [path.join(__dirname, 'services.mjs')], {
    cwd: runDir,
    detached: true,
    stdio: 'ignore',
  })
  services.unref()
  await waitFor('http://127.0.0.1:18197/healthz')
  await waitFor('http://127.0.0.1:18199/')
  // Reset mock platform state endpoint isn't needed; server is fresh per run.
  fs.writeFileSync(path.join(runDir, 'setup.done'), new Date().toISOString())
}
