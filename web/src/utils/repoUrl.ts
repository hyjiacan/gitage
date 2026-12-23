export interface ParsedRepoUrl {
  owner: string
  repo: string
}

const SEGMENT_RE = /^[A-Za-z0-9][A-Za-z0-9._-]*$/
const KNOWN_WEB_SUBPATHS = new Set([
  'tree',
  'src',
  'blob',
  'commits',
  'issues',
  'pulls',
  'releases',
  'wiki',
  'settings',
  'archive',
  'actions',
])

function decodeSegment(seg: string): string {
  try {
    return decodeURIComponent(seg)
  } catch {
    return seg
  }
}

/**
 * Parses a repository URL or shorthand into owner and repo.
 * Supports HTTPS/SSH URLs, SCP-style git@host:group/repo.git, browser URLs
 * such as .../-/tree/main, and plain group/repo shorthand.
 * Nested GitLab groups keep the full path as owner (for example group/sub).
 */
export function parseRepoUrl(input: string): ParsedRepoUrl | null {
  let value = input.trim()
  if (!value) return null
  let path = ''
  if (/^[a-zA-Z][a-zA-Z0-9+.-]*:\/\//.test(value)) {
    try {
      path = new URL(value).pathname
    } catch {
      return null
    }
  } else if (/^[^@\s/]+@[^:/\s]+:.+/.test(value)) {
    path = value.slice(value.indexOf(':') + 1)
  } else if (/^[^/\s]+\.[^/\s]+[:/]/.test(value)) {
    try {
      path = new URL('https://' + value).pathname
    } catch {
      return null
    }
  } else if (/^[A-Za-z0-9][A-Za-z0-9._-]*(\/[A-Za-z0-9][A-Za-z0-9._-]*)+$/.test(value)) {
    path = '/' + value
  } else {
    return null
  }
  path = path.split('#')[0].split('?')[0]
  const marker = path.indexOf('/-/')
  if (marker >= 0) {
    path = path.slice(0, marker)
  }
  let segments = path.split('/').map(decodeSegment).filter(Boolean)
  if (segments.length < 2) return null
  if (segments.length > 2 && KNOWN_WEB_SUBPATHS.has(segments[2].toLowerCase())) {
    segments = segments.slice(0, 2)
  }
  let repo = segments[segments.length - 1]
  if (repo.toLowerCase().endsWith('.git')) {
    repo = repo.slice(0, -4)
  }
  const ownerSegments = segments.slice(0, -1)
  if (!repo || !SEGMENT_RE.test(repo)) return null
  if (ownerSegments.some((seg) => !SEGMENT_RE.test(seg))) return null
  return { owner: ownerSegments.join('/'), repo }
}
