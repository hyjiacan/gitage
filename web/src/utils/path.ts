export function encodePath(p: string): string {
  return p
    .split('/')
    .filter((s) => s.length > 0)
    .map((s) => encodeURIComponent(s))
    .join('/')
}

export function decodePath(p: string): string {
  return p
    .split('/')
    .filter((s) => s.length > 0)
    .map((s) => {
      try {
        return decodeURIComponent(s)
      } catch {
        return s
      }
    })
    .join('/')
}

export function dirname(p: string): string {
  const idx = p.lastIndexOf('/')
  return idx < 0 ? '' : p.slice(0, idx)
}

export function basename(p: string): string {
  const idx = p.lastIndexOf('/')
  return idx < 0 ? p : p.slice(idx + 1)
}

export function extname(p: string): string {
  const b = basename(p)
  const idx = b.lastIndexOf('.')
  return idx <= 0 ? '' : b.slice(idx).toLowerCase()
}

export function normalizePosix(p: string): string {
  const parts = p.split('/')
  const out: string[] = []
  for (const part of parts) {
    if (part === '' || part === '.') continue
    if (part === '..') {
      if (out.length > 0 && out[out.length - 1] !== '..') out.pop()
      else out.push('..')
    } else {
      out.push(part)
    }
  }
  return out.join('/')
}

export function resolveRelative(baseDir: string, rel: string): string {
  if (rel.startsWith('/')) return normalizePosix(rel)
  const combined = baseDir ? `${baseDir}/${rel}` : rel
  return normalizePosix(combined)
}

export function buildRawUrl(owner: string, repo: string, branchKey: string, _contentRoot: string, relPath: string, download = false): string {
  // /raw paths are resolved relative to the branch content root (gitage.config.json path, default docs).
  const encoded = [owner, repo, branchKey, ...relPath.split('/').filter(Boolean)].map(encodeURIComponent).join('/')
  return `/raw/${encoded}${download ? '?download=1' : ''}`
}

export function publicProjectPath(owner: string, repo: string, branchKey: string, relPath = ''): string {
  const base = `/projects/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}/${encodeURIComponent(branchKey)}/`
  return relPath ? base + encodePath(relPath) : base
}

export function encodeURIKeepSlash(p: string): string {
  return encodePath(p)
}
