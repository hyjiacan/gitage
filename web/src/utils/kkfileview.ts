// Standard Base64 (not URL-safe) of a UTF-8 string, then URL-encoded for kkFileView's onlinePreview endpoint.
export function standardBase64(input: string): string {
  const bytes = new TextEncoder().encode(input)
  let binary = ''
  const chunk = 0x8000
  for (let i = 0; i < bytes.length; i += chunk) {
    binary += String.fromCharCode(...bytes.subarray(i, i + chunk))
  }
  return btoa(binary)
}

export function buildKkFileViewUrl(kkBase: string, rawAbsoluteUrl: string): string {
  const base = kkBase.replace(/\/+$/, '')
  // Match the legacy integration: kkFileView fetches the URL after decoding,
  // so pass raw UTF-8 characters (decodeURI keeps reserved escapes intact).
  let target = rawAbsoluteUrl
  try {
    target = decodeURI(rawAbsoluteUrl)
  } catch {
    // Fall back to the encoded URL if decoding fails.
  }
  return `${base}/onlinePreview?url=${encodeURIComponent(standardBase64(target))}`
}

export function absoluteRawUrl(rawUrl: string): string {
  if (/^https?:\/\//i.test(rawUrl)) return rawUrl
  return `${window.location.origin}${rawUrl.startsWith('/') ? '' : '/'}${rawUrl}`
}
