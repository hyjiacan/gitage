/**
 * 模板错误处理函数，提供详细的错误信息和堆栈跟踪
 * @param {Object} options - 引擎选项
 * @param {Node} node - 当前节点
 * @param {Error} e - 原始错误
 * @throws {ParseError}
 */
function raiseTemplateError(options, node, e) {
  // 获取节点位置信息
  const location = node.sourceCodeLocation || {}
  const lineNumber = location.startLine || 0
  const columnNumber = location.startCol || 0
  const raw = node.raw || node.nodeName || ''
  const filename = (options && options.filename) || 'unknown'

  let msg
  let level = 0

  if (e instanceof ParseError) {
    level = e.level + 1

    // 在调试模式下提供更详细的堆栈信息
    if (options && options.debug) {
      msg = `${e.message}
At ${filename}:${lineNumber}:${columnNumber}
${lineNumber.toString().padStart(5, ' ')}:${''.padStart(level, ' ')} ${raw.trim()}`
    } else {
      msg = `${e.message}
${filename}:${lineNumber}:${columnNumber}`
    }
  } else {
    // 原始错误，提供详细的上下文信息
    if (options && options.debug) {
      const paddedLineNumber = lineNumber.toString().padStart(5, ' ')
      msg = `Template Error: ${e.message}
File: ${filename}
Line: ${lineNumber}, Column: ${columnNumber}
${paddedLineNumber}: ${raw.trim()}
${''.padStart(paddedLineNumber.length + 2, ' ')}${''.padStart(raw.trim().length, '^')}
Stack:
${e.stack || 'No stack trace available'}`
    } else {
      msg = `Template Error: ${e.message} (${filename}:${lineNumber}:${columnNumber})`
    }
  }

  throw new ParseError(msg, level)
}

/**
 * 处理模板时的异常
 */
class ParseError extends Error {
  constructor(message, level) {
    super(message)
    this.name = 'ParseError'
    this.level = level || 0
  }
}

module.exports = {
  ParseError,
  raiseTemplateError
}
