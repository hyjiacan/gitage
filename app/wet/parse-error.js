/**
 * 从字符偏移量计算行号和列号
 * @param {string} content - 源代码内容
 * @param {number} offset - 字符偏移量
 * @return {{line: number, column: number}} 行号和列号（从1开始计数）
 */
function getPositionFromOffset(content, offset) {
  if (offset < 0 || offset >= content.length) {
    return { line: 1, column: 1 };
  }

  let line = 1;
  let column = 1;
  let lastNewline = -1;

  for (let i = 0; i <= offset; i++) {
    if (content[i] === '\n') {
      line++;
      lastNewline = i;
    }
  }

  column = offset - lastNewline;
  return { line, column };
}

/**
 * 获取指定行的内容
 * @param {string} content - 源代码内容
 * @param {number} lineNumber - 行号（从1开始）
 * @return {string} 指定行的内容
 */
function getLineContent(content, lineNumber) {
  if (!content || lineNumber < 1) {
    return '';
  }

  const lines = content.split('\n');
  if (lineNumber > lines.length) {
    return '';
  }

  return lines[lineNumber - 1];
}

/**
 * 获取围绕指定行的代码内容
 * @param {string} content - 源代码内容
 * @param {number} lineNumber - 目标行号（从1开始）
 * @param {number} contextLines - 上下文行数
 * @return {Array<{lineNumber: number, content: string, isTarget: boolean}>} 代码行数组
 */
function getCodeContext(content, lineNumber, contextLines = 2) {
  if (!content || lineNumber < 1) {
    return [];
  }

  const lines = content.split('\n');
  if (lineNumber > lines.length) {
    return [];
  }

  const result = [];
  const startLine = Math.max(1, lineNumber - contextLines);
  const endLine = Math.min(lines.length, lineNumber + contextLines);

  for (let i = startLine; i <= endLine; i++) {
    result.push({
      lineNumber: i,
      content: lines[i - 1],
      isTarget: i === lineNumber
    });
  }

  return result;
}

/**
 * 模板错误处理函数，提供详细的错误信息和堆栈跟踪
 * @param {Object} options - 引擎选项
 * @param {Node} node - 当前节点
 * @param {Error} e - 原始错误
 * @throws {ParseError}
 */
function raiseTemplateError(options, node, e) {
  // 获取节点位置信息，提供默认值
  const location = node.sourceCodeLocation || {};
  // 如果没有位置信息，尝试从其他属性获取
  const startOffset = location.startOffset || node.startIndex || node.startOffset || 0;
  const endOffset = location.endOffset || node.endIndex || node.endOffset || 0;
  const raw = node.raw || node.nodeName || node.tagName || '';
  const filename = (options && options.filename) || 'unknown';

  // 尝试从文件内容推断行号和列号
  let lineNumber = location.startLine || node.startLineNumber || node.lineNumber || 0;
  let columnNumber = location.startCol || node.startColumn || node.column || 0;

  // 如果没有行号信息但有文件名和起始偏移量，尝试计算行号
  if ((!lineNumber || lineNumber === 0) && options && options.filename && startOffset > 0) {
    try {
      const fs = require('fs');
      if (fs.existsSync(filename)) {
        const content = fs.readFileSync(filename, 'utf8');
        const pos = getPositionFromOffset(content, startOffset);
        lineNumber = pos.line;
        columnNumber = pos.column;
      }
    } catch (err) {
      // 如果计算失败，继续使用默认值
    }
  }

  let msg;
  let level = 0;

  if (e instanceof ParseError) {
    level = e.level + 1;

    // 在调试模式下提供更详细的堆栈信息
    if (options && options.debug) {
      // 如果有行号信息则显示，否则显示未知位置
      const positionInfo = (lineNumber > 0) ?
        `At ${filename}:${lineNumber}:${columnNumber}` :
        `At ${filename}:unknown position`;

      msg = `${e.message}
${positionInfo}
${lineNumber > 0 ? lineNumber.toString().padStart(5, ' ') : '     '}:${''.padStart(level, ' ')} ${raw.trim()}`;
    } else {
      const positionInfo = (lineNumber > 0) ?
        `${filename}:${lineNumber}:${columnNumber}` :
        `${filename}:unknown position`;
      msg = `${e.message}
${positionInfo}`;
    }
  } else {
    // 原始错误
    const positionInfo = (lineNumber > 0) ?
      `(${filename}:${lineNumber}:${columnNumber})` :
      `(${filename}:unknown position)`;

    // 在调试模式下提供详细的上下文信息
    if (options && options.debug) {
      // 读取文件内容以显示代码上下文
      let codeContext = '';
      try {
        const fs = require('fs');
        if (fs.existsSync(filename)) {
          const content = fs.readFileSync(filename, 'utf8');
          const contextLines = getCodeContext(content, lineNumber, 2);

          codeContext = contextLines.map(line => {
            const paddedLineNumber = line.lineNumber.toString().padStart(5, ' ');
            if (line.isTarget) {
              // 对于目标行，显示代码和指示符
              // 计算指示符的位置，使其对齐到具体的错误位置
              let indicator = '';
              if (columnNumber > 0 && raw.trim().length > 0) {
                // 确保指示符不会超出行长度
                const actualColumn = Math.min(columnNumber, line.content.length + 1);
                // 确保指示符长度至少为1
                const indicatorLength = Math.max(1, Math.min(raw.trim().length, Math.max(1, line.content.length - actualColumn + 1)));
                indicator = ''.padStart(actualColumn - 1, ' ') + ''.padStart(indicatorLength, '^');
              } else {
                // 如果没有具体的列信息，至少显示一行指示符
                const indicatorLength = Math.max(1, Math.min(raw.trim().length || 10, line.content.length));
                indicator = ''.padStart(Math.floor(line.content.length / 2) - Math.floor(indicatorLength / 2), ' ') + ''.padStart(indicatorLength, '^');
              }
              return `${paddedLineNumber}: ${line.content}\n${''.padStart(paddedLineNumber.length + 2, ' ')}${indicator}`;
            } else {
              // 对于上下文行，只显示代码
              return `${paddedLineNumber}: ${line.content}`;
            }
          }).join('\n');
        }
      } catch (readErr) {
        // 如果读取文件失败，继续使用默认值
        codeContext = 'Failed to read file content';
      }

      // 如果无法获取有效的代码上下文，显示基本位置信息
      if (codeContext && lineNumber > 0) {
        msg = `Template Error: ${e.message}
File: ${filename}
Line: ${lineNumber}, Column: ${columnNumber}
${codeContext}
Stack:
${e.stack || 'No stack trace available'}`;
      } else {
        // 降级到基本错误信息
        msg = `Template Error: ${e.message} ${positionInfo}
Stack:
${e.stack || 'No stack trace available'}`;
      }
    } else {
      // 非调试模式下只显示基本信息
      msg = `Template Error: ${e.message} ${positionInfo}`;
    }
  }

  throw new ParseError(msg, level);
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
