import type { PasswordPolicy } from '@/types'

export const defaultPasswordPolicy: PasswordPolicy = {
  minLength: 8,
  requireUpper: false,
  requireLower: false,
  requireDigit: false,
  requireSymbol: false,
}

function normalizePolicy(policy?: Partial<PasswordPolicy> | null): PasswordPolicy {
  const min = Number(policy?.minLength ?? 8)
  return {
    minLength: Number.isFinite(min) ? Math.min(64, Math.max(8, Math.trunc(min))) : 8,
    requireUpper: !!policy?.requireUpper,
    requireLower: !!policy?.requireLower,
    requireDigit: !!policy?.requireDigit,
    requireSymbol: !!policy?.requireSymbol,
  }
}

/** Mirrors backend ValidatePasswordWithPolicy so client and server messages agree. */
export function validatePassword(password: string, rawPolicy?: Partial<PasswordPolicy> | null): string {
  const policy = normalizePolicy(rawPolicy)
  const chars = Array.from(password)
  if (chars.length < policy.minLength) return `密码长度至少 ${policy.minLength} 位`
  if (password.length > 256) return '密码过长'
  let hasUpper = false
  let hasLower = false
  let hasDigit = false
  let hasSymbol = false
  for (const ch of chars) {
    const upper = ch === ch.toUpperCase() && ch !== ch.toLowerCase()
    const lower = ch === ch.toLowerCase() && ch !== ch.toUpperCase()
    if (upper) hasUpper = true
    else if (lower) hasLower = true
    else if (ch >= '0' && ch <= '9') hasDigit = true
    else hasSymbol = true
  }
  if (policy.requireUpper && !hasUpper) return '密码必须包含至少一个大写字母'
  if (policy.requireLower && !hasLower) return '密码必须包含至少一个小写字母'
  if (policy.requireDigit && !hasDigit) return '密码必须包含至少一个数字'
  if (policy.requireSymbol && !hasSymbol) return '密码必须包含至少一个符号（非字母数字字符）'
  return ''
}

export interface PasswordRequirement {
  label: string
  met: boolean
}

export function passwordRequirements(password: string, rawPolicy?: Partial<PasswordPolicy> | null): PasswordRequirement[] {
  const policy = normalizePolicy(rawPolicy)
  const chars = Array.from(password)
  let hasUpper = false
  let hasLower = false
  let hasDigit = false
  let hasSymbol = false
  for (const ch of chars) {
    const upper = ch === ch.toUpperCase() && ch !== ch.toLowerCase()
    const lower = ch === ch.toLowerCase() && ch !== ch.toUpperCase()
    if (upper) hasUpper = true
    else if (lower) hasLower = true
    else if (ch >= '0' && ch <= '9') hasDigit = true
    else hasSymbol = true
  }
  const reqs: PasswordRequirement[] = [{ label: `至少 ${policy.minLength} 位`, met: chars.length >= policy.minLength }]
  if (policy.requireUpper) reqs.push({ label: '包含大写字母', met: hasUpper })
  if (policy.requireLower) reqs.push({ label: '包含小写字母', met: hasLower })
  if (policy.requireDigit) reqs.push({ label: '包含数字', met: hasDigit })
  if (policy.requireSymbol) reqs.push({ label: '包含符号', met: hasSymbol })
  return reqs
}

export function passwordPolicyHint(rawPolicy?: Partial<PasswordPolicy> | null): string {
  const policy = normalizePolicy(rawPolicy)
  const parts = [`至少 ${policy.minLength} 位`]
  const extra: string[] = []
  if (policy.requireUpper) extra.push('大写字母')
  if (policy.requireLower) extra.push('小写字母')
  if (policy.requireDigit) extra.push('数字')
  if (policy.requireSymbol) extra.push('符号')
  return extra.length > 0 ? `${parts[0]}，需包含：${extra.join('、')}` : parts[0]
}
