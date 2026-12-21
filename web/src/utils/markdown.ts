import MarkdownIt from 'markdown-it'
import hljs from 'highlight.js/lib/common'
import 'highlight.js/styles/github.css'
import { dirname, encodePath, normalizePosix } from './path'

export interface TocItem {
  id: string
  text: string
  level: number
}

export interface MarkdownEnv {
  owner: string
  repo: string
  branchKey: string
  contentRoot: string
  currentPath: string
  toc?: TocItem[]
  slugCounts?: Record<string, number>
}

function escapeHtml(s: string): string {
  return s
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
}

function highlightCodeToHtml(code: string, lang: string): string {
  let highlighted: string
  if (lang && hljs.getLanguage(lang)) {
    try {
      highlighted = hljs.highlight(code, { language: lang, ignoreIllegals: true }).value
    } catch {
      highlighted = escapeHtml(code)
    }
  } else {
    highlighted = escapeHtml(code)
  }
  const cls = lang ? ` class="hljs language-${escapeHtml(lang)}"` : ' class="hljs"'
  return `<pre class="hljs"><code${cls}>${highlighted}</code></pre>`
}

function langFromExt(ext: string): string {
  const map: Record<string, string> = {
    '.js': 'javascript',
    '.mjs': 'javascript',
    '.ts': 'typescript',
    '.json': 'json',
    '.css': 'css',
    '.html': 'xml',
    '.htm': 'xml',
    '.xml': 'xml',
    '.java': 'java',
    '.cs': 'csharp',
    '.cpp': 'cpp',
    '.h': 'cpp',
    '.c': 'c',
    '.go': 'go',
    '.py': 'python',
    '.sh': 'bash',
    '.sql': 'sql',
    '.md': 'markdown',
    '.markdown': 'markdown',
    '.txt': 'plaintext',
    '.log': 'plaintext',
  }
  return map[ext.toLowerCase()] || ''
}

export function highlightCode(code: string, ext: string): string {
  const lang = langFromExt(ext)
  if (lang && lang !== 'plaintext' && hljs.getLanguage(lang)) {
    try {
      return hljs.highlight(code, { language: lang, ignoreIllegals: true }).value
    } catch {
      return escapeHtml(code)
    }
  }
  return escapeHtml(code)
}

export function looksLikeMarkdown(content: string): boolean {
  const trimmed = content.replace(/^﻿/, '').trimStart()
  if (!trimmed) return false
  let score = 0
  const lines = trimmed.split('\n').slice(0, 80)
  for (const line of lines) {
    const l = line.trim()
    if (/^#{1,6}\s/.test(l)) score += 2
    if (/^([-*+]|\d+\.)\s/.test(l)) score += 1
    if (/!?\[[^\]]*\]\([^)]+\)/.test(l) || l.startsWith('```')) score += 2
    if (score >= 2) return true
  }
  return false
}

function rewriteResource(href: string, env: MarkdownEnv, kind: 'image' | 'link'): string {
  if (!href) return href
  const trimmed = href.trim()
  if (/^(https?:|mailto:|tel:|data:|javascript:|#)/i.test(trimmed)) return href
  if (trimmed.startsWith('/')) return href
  const hashIdx = trimmed.indexOf('#')
  const hash = hashIdx >= 0 ? trimmed.slice(hashIdx) : ''
  const beforeHash = hashIdx >= 0 ? trimmed.slice(0, hashIdx) : trimmed
  const queryIdx = beforeHash.indexOf('?')
  const query = queryIdx >= 0 ? beforeHash.slice(queryIdx) : ''
  const pathPart = queryIdx >= 0 ? beforeHash.slice(0, queryIdx) : beforeHash
  const resolved = normalizePosix(dirname(env.currentPath) + '/' + pathPart)
  if (resolved.startsWith('../')) return href
  if (kind === 'image') {
    return `/raw/${encodeURIComponent(env.owner)}/${encodeURIComponent(env.repo)}/${encodeURIComponent(env.branchKey)}/${encodePath(resolved)}${query}${hash}`
  }
  // links
  const lower = resolved.toLowerCase()
  if (lower.endsWith('.md') || lower.endsWith('.markdown')) {
    const base = `/projects/${encodeURIComponent(env.owner)}/${encodeURIComponent(env.repo)}/${encodeURIComponent(env.branchKey)}/`
    return `${base}${encodePath(resolved)}${query}${hash}`
  }
  return `/raw/${encodeURIComponent(env.owner)}/${encodeURIComponent(env.repo)}/${encodeURIComponent(env.branchKey)}/${encodePath(resolved)}${query}${hash}`
}

function createMd(): any {
  const md: any = new MarkdownIt({
    html: false,
    linkify: true,
    breaks: false,
    typographer: false,
  })
  md.renderer.rules.fence = (tokens: any, idx: number) => {
    const token = tokens[idx]
    const info = token.info ? md.utils.unescapeAll(token.info).trim() : ''
    const lang = info.split(/\s+/)[0].toLowerCase()
    const code = token.content
    if (lang === 'mermaid') {
      return `<div class="mermaid-block"><pre class="mermaid">${escapeHtml(code)}</pre></div>`
    }
    if (lang) {
      let highlighted: string
      if (hljs.getLanguage(lang)) {
        try {
          highlighted = hljs.highlight(code, { language: lang, ignoreIllegals: true }).value
        } catch {
          highlighted = escapeHtml(code)
        }
      } else {
        highlighted = escapeHtml(code)
      }
      return `<pre class="hljs"><code class="hljs language-${escapeHtml(lang)}">${highlighted}</code></pre>`
    }
    return `<pre class="hljs"><code class="hljs">${escapeHtml(code)}</code></pre>`
  }
  // Wrap tables in a horizontal scroll container so wide tables never overflow the page.
  md.renderer.rules.table_open = () => '<div class="table-scroll"><table>\n'
  md.renderer.rules.table_close = () => '</table></div>\n'
  md.renderer.rules.image = (tokens: any, idx: number, options: any, env: any, self: any) => {
    const token = tokens[idx]
    const srcIndex = token.attrIndex('src')
    if (srcIndex >= 0 && token.attrs) {
      token.attrs[srcIndex][1] = rewriteResource(token.attrs[srcIndex][1], env as unknown as MarkdownEnv, 'image')
    }
    return self.renderToken(tokens, idx, options)
  }
  md.renderer.rules.link_open = (tokens: any, idx: number, options: any, env: any, self: any) => {
    const token = tokens[idx]
    const hrefIndex = token.attrIndex('href')
    if (hrefIndex >= 0 && token.attrs) {
      const original = token.attrs[hrefIndex][1]
      token.attrs[hrefIndex][1] = rewriteResource(original, env as unknown as MarkdownEnv, 'link')
      if (/^https?:\/\//i.test(original)) {
        token.attrSet('target', '_blank')
        token.attrSet('rel', 'noopener noreferrer nofollow')
      }
    }
    return self.renderToken(tokens, idx, options)
  }
  md.renderer.rules.heading_open = (tokens: any, idx: number, options: any, env: any, self: any) => {
    const mdenv = env as unknown as MarkdownEnv
    const token = tokens[idx]
    const inline = tokens[idx + 1]
    const text = inline && inline.type === 'inline' ? inline.content : ''
    const base = encodeURI(text.trim()) || 'section'
    mdenv.slugCounts = mdenv.slugCounts || {}
    const count = mdenv.slugCounts[base] || 0
    mdenv.slugCounts[base] = count + 1
    const slug = count === 0 ? base : `${base}-${count}`
    token.attrSet('id', slug)
    const level = parseInt(token.tag.slice(1), 10)
    mdenv.toc = mdenv.toc || []
    mdenv.toc.push({ id: slug, text, level })
    return self.renderToken(tokens, idx, options)
  }
  return md
}

const md = createMd()

export function renderMarkdown(content: string, env: MarkdownEnv): { html: string; toc: TocItem[] } {
  const fullEnv: MarkdownEnv = { ...env, toc: [], slugCounts: {} }
  const html = md.render(content, fullEnv)
  return { html, toc: fullEnv.toc || [] }
}

export { escapeHtml }
