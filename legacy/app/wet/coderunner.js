/* eslint-disable no-prototype-builtins */
// 此模块用于动态执行代码

const scope = require('./scope')

/**
 * t-for 的 continue 支持
 * @param {string} expression
 * @return {string}
 */
function getContinueStatement(expression) {
  if (!expression) {
    return ''
  }
  return `if (${expression}) {
    continue
  }`
}

/**
 * t-for 的 break 支持
 * @param {string} expression
 * @return {string}
 */
function getBreakStatement(expression) {
  if (!expression) {
    return ''
  }
  return `if (${expression}) {
    break
  }`
}

/**
 * 可以作为变量名的字符集
 * @type {string}
 */
const VAR_CHARS = '$_QWERTYUIOPLKJHGFDSAZXCVBNMqwertyuioplkjhgfdsazxcvbnm0123456789'
const VAR_CHARS_LENGTH = VAR_CHARS.length

/**
 * 获取一个随机的变量名称（长度为 32 位）
 * @return {string}
 */
function getRandomVarName() {
  const result = ['__']

  // 生成30个字符
  for (let i = 0; i < 30; i++) {
    result.push(VAR_CHARS.charAt(Math.floor(Math.random() * VAR_CHARS_LENGTH)))
  }

  return result.join('')
}

module.exports = {
  /**
   * 运行动态代码
   * 利用 ES6 的自动解构将对象处理成参数列表
   * @param {string} code 待执行的代码体
   * @param {{}} context 要执行代码的上下文（用于提供执行作用域的数据）
   * @return {*}
   */
  runCode(code, context) {
    try {
      return new Function(`{${Object.keys(context).join(',')}}`, code)(context)
    } catch (e) {
      // 提供更清晰的错误信息
      throw new Error(`Failed to execute code: ${e.message}\nCode: ${code}`)
    }
  },

  /**
   * t-for 数组迭代
   * @param {{}} context
   * @param {string} key 循环时的索引变量名
   * @param {string} value 循环时的值变量名
   * @param {string} data 待迭代的数据变量名
   * @param {string} range 指定的范围，用以支持 1-9 这样的写法
   * @param {number} step 循环的步长
   * @param {string} continueOn continue 条件表达式
   * @param {string} breakOn break 条件表达式
   * @return {*}
   */
  runForOf(context, {
    key, value, data, range, step,
    continueOn, breakOn
  }) {
    // 检查context是否存在
    if (!context) {
      throw new Error('Context is not defined')
    }

    // 检查step是否有效
    if (typeof step !== 'number' || step <= 0) {
      throw new Error(`Invalid step value: ${step}`)
    }

    // 指定了范围的时候，将范围解析成数组
    if (range) {
      let from
      let to

      if (/^[0-9]+$/.test(range)) {
        // data 是数值
        from = 0
        to = parseInt(range)
      } else {
        // data 是范围
        const parts = range.split('-')
        if (parts.length !== 2) {
          throw new Error(`Invalid range format: ${range}`)
        }
        from = parseInt(parts[0])
        to = parseInt(parts[1])
      }

      // 检查范围值是否有效
      if (isNaN(from) || isNaN(to)) {
        throw new Error(`Invalid range values: ${range}`)
      }

      // 创建一个临时变量，
      // 用来存储数据
      // 避免与 context 中的项发生冲突
      const resultVarName = getRandomVarName()

      // 设置一个动态的数据变量
      // 将其名称设置到 data 上，
      // 以在后面的代码中使用与用户指定变量名时相同的逻辑
      data = getRandomVarName()
      const newContext = {
        ...context,
        [data]: []
      }
      for (let i = from; i <= to; i++) {
        newContext[data].push(i)
      }
      // 更新context为新的上下文对象
      const finalContext = scope.merge({[data]: newContext[data]}, context)

      const code = `
      const ${resultVarName} = []
      for (let ${key} = 0; ${key} < ${data}.length; ${key}+=${step}) {
        const ${value} = ${data}[${key}]
        ${getContinueStatement(continueOn)}
        ${getBreakStatement(breakOn)}
        ${resultVarName}.push({
         "${key}": ${key},
         "${value}": ${value}
        })
      }
      return ${resultVarName}`

      try {
        const result = this.runCode(code, finalContext)
        return result
      } catch (e) {
        // 提供更清晰的错误信息
        throw new Error(`Failed to execute for-of loop: ${e.message}\nCode: ${code}`)
      }
    } else {
      // 检查数据是否存在（仅在非范围模式下检查）
      // 变量名可能包含多级调用，如 a.b.c，此处只需要判定第一级
      const varName = data.split('.')[0]
      if (!context.hasOwnProperty(varName)) {
        // 数据不存在，抛出错误
        throw new Error(`Variable "${varName}" is not defined`)
      }

      const targetData = this.runCode(`return ${data}`, context)

      // 检查数据是否为数组
      if (!Array.isArray(targetData)) {
        throw new Error(`Variable "${data}" is not an array`)
      }
    }

    // 如果没有指定 key
    key = key || getRandomVarName()

    // 检查变量名是否有效
    if (!key || typeof key !== 'string') {
      throw new Error(`Invalid key variable name: ${key}`)
    }

    // 检查值变量名是否有效
    if (!value || typeof value !== 'string') {
      throw new Error(`Invalid value variable name: ${value}`)
    }

    // 创建一个临时变量，
    // 用来存储数据
    // 避免与 context 中的项发生冲突
    const resultVarName = getRandomVarName()

    const code = `
    const ${resultVarName} = []
    for (let ${key} = 0; ${key} < ${data}.length; ${key}+=${step}) {
      const ${value} = ${data}[${key}]
      ${getContinueStatement(continueOn)}
      ${getBreakStatement(breakOn)}
      ${resultVarName}.push({
       "${key}": ${key},
       "${value}": ${value}
      })
    }
    return ${resultVarName}`

    try {
      return this.runCode(code, context)
    } catch (e) {
      // 提供更清晰的错误信息
      throw new Error(`Failed to execute for-of loop: ${e.message}\nCode: ${code}`)
    }
  },

  /**
   * 对象迭代
   * @param {{}} context
   * @param {string} key 迭代时的对象键名
   * @param {string} value 迭代时的对象键值
   * @param {string} data 待迭代的数据变量名
   * @param {string} continueOn continue 条件表达式
   * @param {string} breakOn break 条件表达式
   * @return {*}
   */
  runForIn(context, {
    key, value, data,
    continueOn, breakOn
  }) {
    // 检查context是否存在
    if (!context) {
      throw new Error('Context is not defined')
    }

    // 检查数据是否存在
    // 变量名可能包含多级调用，如 a.b.c，此处只需要判定第一级
    const varName = data.split('.')[0]
    if (!context.hasOwnProperty(varName)) {
      // 数据不存在，抛出错误
      throw new Error(`Variable "${varName}" is not defined`)
    }

    // 检查数据是否为对象
    const targetData = this.runCode(`return ${data}`, context)
    if (typeof targetData !== 'object' || targetData === null || Array.isArray(targetData)) {
      throw new Error(`Variable "${data}" is not an object`)
    }

    // 未指定数据项键名时
    key = key || getRandomVarName()

    // 检查变量名是否有效
    if (!key || typeof key !== 'string') {
      throw new Error(`Invalid key variable name: ${key}`)
    }

    // 检查值变量名是否有效
    if (!value || typeof value !== 'string') {
      throw new Error(`Invalid value variable name: ${value}`)
    }

    // 创建一个临时变量，
    // 用来存储数据
    // 避免与 context 中的项发生冲突
    const resultVarName = getRandomVarName()

    const code = `
    const ${resultVarName} = []
    for(const ${key} in ${data}) {
      if (!${data}.hasOwnProperty(${key})) {
        continue
      }
      const ${value} = ${data}[${key}]
      ${getContinueStatement(continueOn)}
      ${getBreakStatement(breakOn)}
      ${resultVarName}.push({
        "__loop_key__": ${key},
        "__loop_value__": ${value},
        "${value}": ${value}${key ? `, "${key}": ${key}` : ''}
      })
    }
    return ${resultVarName}`

    try {
      const result = this.runCode(code, context)
      return result
    } catch (e) {
      // 提供更清晰的错误信息
      throw new Error(`Failed to execute for-in loop: ${e.message}\nCode: ${code}`)
    }
  },

  /**
   * 从上下文中计算表达式的值
   * @param {{}} context
   * @param {string} expression
   * @return {*}
   */
  getExpressionValue(context, expression) {
    // 检查context是否存在
    if (!context) {
      throw new Error('Context is not defined')
    }

    // 检查表达式是否存在
    if (!expression && expression !== '') {
      throw new Error('Expression is not defined')
    }

    try {
      return this.runCode(`return ${expression}`, context)
    } catch (e) {
      // 提供更清晰的错误信息
      throw new Error(`Failed to evaluate expression "${expression}": ${e.message}`)
    }
  },
  /**
   * 从字符串中解析表达式 {{}} 包围的内容（同步版本，向后兼容）
   * @param {string} content
   * @param {{}} context
   * @return {string}
   */
  resolveExpression(content, context) {
    // 检查context是否存在
    if (!context) {
      throw new Error('Context is not defined')
    }

    // 检查内容是否存在
    if (content === undefined || content === null) {
      return ''
    }

    if (/^\s*$/.test(content)) {
      return content
    }

    try {
      return content
        // 解析表达式
        .replace(/{{2}([\s\S]+?)}{2}/g, (input, exp) => {
          // 需要移除内容前后的空白字符
          try {
            const value = this.getExpressionValue(context, exp.trim())

            let strValue
            // 如果返回值是对象，那么在显示的时候，就处理成 JSON
            if (Object.prototype.toString.call(value) === '[object Object]') {
              strValue = JSON.stringify(value)
            } else {
              strValue = String(value)
            }
            // 保持原数据，用于 t-html 的渲染
            // 使用Scope的get方法获取__useRawHTML
            const useRawHTML = context.__useRawHTML
            if (useRawHTML) {
              return strValue
            }
            // 转义 <> 符号
            // 避免注入脚本
            return strValue.replace(/[<>]/g, match => {
              return match === '<' ? '&lt;' : '&gt;'
            })
          } catch (e) {
            // 抛出自定义错误，提供更清晰的信息
            throw new Error(`Cannot resolve expression "${exp.trim()}": ${e.message}`)
          }
        })
    } catch (e) {
      // 提供更清晰的错误信息
      throw new Error(`Failed to resolve expressions in content: ${e.message}\nContent: ${content.substring(0, 100)}${content.length > 100 ? '...' : ''}`)
    }
  },

  /**
   * 从字符串中解析表达式 {{}} 包围的内容（异步版本，支持 Promise 等待）
   * @param {string} content
   * @param {{}} context
   * @return {Promise<string>}
   */
  async resolveExpressionAsync(content, context) {
    // 检查context是否存在
    if (!context) {
      throw new Error('Context is not defined')
    }

    // 检查内容是否存在
    if (content === undefined || content === null) {
      return ''
    }

    if (/^\s*$/.test(content)) {
      return content
    }

    try {
      // 使用异步替换函数处理表达式
      const result = await this.asyncReplace(content, /{{2}([\s\S]+?)}{2}/g, async (input, exp) => {
        // 需要移除内容前后的空白字符
        try {
          let value = this.getExpressionValue(context, exp.trim())

          // 检查返回值是否为 Promise，如果是则等待其完成
          if (value instanceof Promise) {
            value = await value
          }

          let strValue
          // 如果返回值是对象，那么在显示的时候，就处理成 JSON
          if (Object.prototype.toString.call(value) === '[object Object]') {
            strValue = JSON.stringify(value)
          } else {
            strValue = String(value)
          }
          // 保持原数据，用于 t-html 的渲染
          // 使用Scope的get方法获取__useRawHTML
          const useRawHTML = context.__useRawHTML
          if (useRawHTML) {
            return strValue
          }
          // 转义 <> 符号
          // 避免注入脚本
          return strValue.replace(/[<>]/g, match => {
            return match === '<' ? '&lt;' : '&gt;'
          })
        } catch (e) {
          // 抛出自定义错误，提供更清晰的信息
          throw new Error(`Cannot resolve expression "${exp.trim()}": ${e.message}`)
        }
      })

      return result
    } catch (e) {
      // 提供更清晰的错误信息
      throw new Error(`Failed to resolve expressions in content: ${e.message}\nContent: ${content.substring(0, 100)}${content.length > 100 ? '...' : ''}`)
    }
  },

  /**
   * 异步字符串替换函数
   * @param {string} str
   * @param {RegExp} regexp
   * @param {Function} replacer
   * @return {Promise<string>}
   */
  async asyncReplace(str, regexp, replacer) {
    const matches = []
    let match
    const regexCopy = new RegExp(regexp.source, regexp.flags)

    // 收集所有匹配项
    while ((match = regexCopy.exec(str)) !== null) {
      matches.push(match)
      // 避免无限循环
      if (match.index === regexCopy.lastIndex) {
        regexCopy.lastIndex++
      }
    }

    // 并行处理所有匹配项
    const replacements = await Promise.all(
      matches.map(match => replacer(...match))
    )

    // 执行替换
    let result = str
    let offset = 0
    for (let i = 0; i < matches.length; i++) {
      const match = matches[i]
      const replacement = replacements[i]
      const startIndex = match.index + offset
      const endIndex = startIndex + match[0].length
      result = result.slice(0, startIndex) + replacement + result.slice(endIndex)
      offset += replacement.length - match[0].length
    }

    return result
  }
}
