/** RFC 3986 percent-encoding for a single URL path segment (UTF-8, uppercase hex). */
export function encodeSegment(s: string): string {
  return encodeURIComponent(s).replace(/[!'()*]/g, (c) => '%' + c.charCodeAt(0).toString(16).toUpperCase())
}

/** Strict percent-decoding of a single path segment; returns null on malformed input. */
export function decodeSegment(s: string): string | null {
  if (!s.includes('%')) return s
  try {
    return decodeURIComponent(s)
  } catch {
    return null
  }
}

export function encodePath(p: string): string {
  return p
    .split('/')
    .filter((s) => s.length > 0)
    .map((s) => encodeSegment(s))
    .join('/')
}

export function decodePath(p: string): string {
  return p
    .split('/')
    .filter((s) => s.length > 0)
    .map((s) => decodeSegment(s) ?? s)
    .join('/')
}

/** Canonical branchKey (percent-encoded branch name, e.g. "feature%2Fx"). */
export function encodeBranchKey(branch: string): string {
  return encodeSegment(branch)
}

/**
 * Normalizes a vue-router branch route param into a canonical branchKey.
 * vue-router has already percent-decoded the route param once, so the value
 * is the real branch name (possibly containing '/').
 */
export function branchKeyFromRouteParam(raw: string): string {
  if (!raw) return ''
  return encodeBranchKey(raw)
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

// branchKey must be the canonical percent-encoded branch segment.
export function buildRawUrl(owner: string, repo: string, branchKey: string, _contentRoot: string, relPath: string, download = false): string {
  // /raw paths are resolved relative to the branch content root (gitage.config.json path, default docs).
  const encoded = [
    encodeSegment(owner),
    encodeSegment(repo),
    branchKey,
    ...relPath.split('/').filter(Boolean).map(encodeSegment),
  ].join('/')
  return `/raw/${encoded}${download ? '?download=1' : ''}`
}

// branchKey must be the canonical percent-encoded branch segment.
export function publicProjectPath(owner: string, repo: string, branchKey: string, relPath = ''): string {
  const base = `/projects/${encodeSegment(owner)}/${encodeSegment(repo)}/${branchKey}/`
  return relPath ? base + encodePath(relPath) : base
}

export function publicUserPath(owner: string): string {
  return `/projects/${encodeSegment(owner)}/`
}

export function encodeURIKeepSlash(p: string): string {
  return encodePath(p)
}
