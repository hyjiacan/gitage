// simple javascript template engine

const crypto = require('crypto')
const fs = require('fs')
const path = require('path')
const util = require('util')
const { Parser } = require('htmlparser2')
const runner = require('./coderunner')
const TAGS = require('./tags')
const { raiseTemplateError } = require('./parse-error')
const scope = require('./scope')
const TemplateNode = require('./TemplateNode')

class Engine {
  // htmlparser 解析出的树缓存
  static DOM_CACHE = Object.create(null)

  /**
   *
   * @param content
   * @param context
   * @param {{}} [options]
   * @param {boolean} [options.debug=false]
   * @param {boolean} [options.cache=false]
   * @param {boolean} [options.filename] 模板文件路径
   */
  constructor(content, context, options) {
    // 用于渲染树的节点缓存
    this.TREE_CACHE = Object.create(null)
    this.content = content
    // 将普通对象context转换为Scope实例
    this.context = context || {};
    this.options = {
      cache: false,
      ...options
    }
    // 用于记录已处理的错误，防止重复显示
    this.errorCache = new Set();
  }

  async render() {
    // 检查内容是否存在
    if (!this.content) {
      return '';
    }

    const dom = this.parseDOM(this.content, this.options.cache)

    // 检查dom是否存在且为数组
    if (!Array.isArray(dom)) {
      return '';
    }

    // 顺序处理DOM节点，确保条件语句能够正确处理
    const html = []
    for (const element of dom) {
      const result = await this.parseElement(element, this.context)
      html.push(result)
    }

    // 处理不需要被解析的 {{ }} 符号
    return html.join('').replace(/([{}])!\1/g, (match, ch) => {
      return ch + ch
    })
  }


  /**
   *
   * @param {Node} node
   * @param children
   * @return {string|*}
   */
  renderTemplateTag({tagName}, children) {
    if (!this.options.debug) {
      return children
    }
    return `<!-- ${tagName} BEGIN -->
${children}
<!-- ${tagName} END -->`
  }

  /**
   * 获取节点类型
   * @param {Object} node htmlparser2节点或TemplateNode
   * @return {number} 节点类型
   */
  getNodeType(node) {
    if (!node) {
      return 0; // UNKNOWN
    }

    // 处理TemplateNode实例
    if (node instanceof TemplateNode) {
      switch (node.type) {
        case 'text':
          return 3; // TEXT_NODE
        case 'comment':
          return 8; // COMMENT_NODE
        case 'doctype':
          return 10; // DOCUMENT_TYPE_NODE
        case 'element':
          return 1; // ELEMENT_NODE
        default:
          return 0; // UNKNOWN
      }
    }

    // 处理传统的htmlparser2节点
    if (!node.nodeName) {
      return 0; // UNKNOWN
    }

    switch (node.nodeName) {
      case '#text':
        return 3; // TEXT_NODE
      case '#comment':
        return 8; // COMMENT_NODE
      case '#documentType':
        return 10; // DOCUMENT_TYPE_NODE
      case '#cdata-section':
        return 4; // CDATA_SECTION_NODE
      default:
        return 1; // ELEMENT_NODE
    }
  }

  /**
   * 获取节点的子节点
   * @param {Object} node htmlparser2节点或TemplateNode
   * @return {Array} 子节点数组
   */
  getChildNodes(node) {
    if (!node) return [];

    // 对于TemplateNode实例
    if (node instanceof TemplateNode) {
      return node.childNodes || [];
    }

    // 对于所有元素节点，子节点都在childNodes中（htmlparser2的行为）
    if (node.childNodes) {
      return node.childNodes;
    }

    return [];
  }

  /**
   * 检查节点是否为自闭合标签
   * @param {Object} node htmlparser2节点或TemplateNode
   * @return {boolean} 是否为自闭合标签
   */
  isSelfClosingTag(node) {
    // 检查节点是否存在
    if (!node) {
      return false;
    }

    // 获取标签名，兼容TemplateNode和htmlparser2节点
    let tagName;
    if (node instanceof TemplateNode) {
      tagName = node.tagName;
    } else {
      tagName = node.tagName;
    }

    if (!tagName) {
      return false;
    }

    tagName = tagName.toLowerCase();

    // HTML规范中的自闭合标签列表
    const selfClosingTags = [
      'area', 'base', 'br', 'col', 'embed', 'hr', 'img', 'input',
      'link', 'meta', 'param', 'source', 'track', 'wbr'
    ];

    // 模板标签也视为自闭合标签
    const templateTags = [
      't-include', 't-hole'
    ];

    return selfClosingTags.includes(tagName) || templateTags.includes(tagName);
  }

  /**
   * 检查节点是否为元素节点
   * @param {Object} node htmlparser2节点或TemplateNode
   * @return {boolean} 是否为元素节点
   */
  isElementNode(node) {
    if (!node) return false;

    // 对于TemplateNode实例
    if (node instanceof TemplateNode) {
      return node.type === 'element';
    }

    return this.getNodeType(node) === 1; // ELEMENT_NODE
  }

  /**
   * 检查节点是否为文本节点
   * @param {Object} node htmlparser2节点或TemplateNode
   * @return {boolean} 是否为文本节点
   */
  isTextNode(node) {
    if (!node) return false;

    // 对于TemplateNode实例
    if (node instanceof TemplateNode) {
      return node.type === 'text';
    }

    return this.getNodeType(node) === 3; // TEXT_NODE
  }

  /**
   *
   * @param {Node} node
   * @param {Object} context
   * @return {Promise<boolean|string>}
   */
  /**
   * 统一处理模板标签（包括传统标签和template标签）
   * @param {Node} node - 当前节点
   * @param {Object} context - 上下文
   * @return {Promise<boolean|string>} 渲染结果
   */
  async renderTemplateTags(node, context) {
    // console.log(`Rendering template tag: ${node.tagName}`);
    // 首先检查是否为传统的模板标签（不是template标签）
    // 这样可以避免不必要的标准化操作
    if (node.tagName !== 'template' && Object.values(TAGS).includes(node.tagName)) {
      // console.log(`Processing traditional tag: ${node.tagName}`);
      // 直接处理传统标签
      switch (node.tagName) {
        case TAGS.FOR:
          return this.renderTemplateTag(node, await this.renderFor(node, context));
        case TAGS.IF:
          return this.renderTemplateTag(node, await this.renderIf(node, context));
        case TAGS.ELIF:
          return this.renderTemplateTag(node, await this.renderElif(node, context));
        case TAGS.ELSE:
          return this.renderTemplateTag(node, await this.renderElse(node, context));
        case TAGS.WITH:
          return this.renderTemplateTag(node, await this.renderWith(node, context));
        case TAGS.TREE:
          return this.renderTemplateTag(node, await this.renderTree(node, context));
        case TAGS.CHILDREN:
          return this.renderTemplateTag(node, this.prepareTreeChildren(node, context));
        case TAGS.INCLUDE:
          return this.renderTemplateTag(node, await this.renderInclude(node, context));
        case TAGS.HTML:
          return this.renderTemplateTag(node, await this.renderHTML(node, context));
        case TAGS.HOLE:
          return this.renderTemplateTag(node, await this.renderHole(node, context));
        case TAGS.FILL:
          throw new Error(`${TAGS.FILL} must be a child of ${TAGS.INCLUDE}`);
        default:
          return false;
      }
    }

    // 只有在必要时才进行标准化处理（针对template标签）
    if (node.tagName === 'template') {
      // console.log(`Processing template tag: ${node.tagName}`);
      const processedNode = this.normalizeTemplateNode(node);

      // 如果无法处理该节点，返回false
      if (!processedNode) {
        return false;
      }

      // 根据标签名调用相应的处理函数
      switch (processedNode.tagName) {
        case TAGS.FOR:
          return this.renderTemplateTag(node, await this.renderFor(processedNode, context));
        case TAGS.IF:
          return this.renderTemplateTag(node, await this.renderIf(processedNode, context));
        case TAGS.ELIF:
          return this.renderTemplateTag(node, await this.renderElif(processedNode, context));
        case TAGS.ELSE:
          return this.renderTemplateTag(node, await this.renderElse(processedNode, context));
        case TAGS.WITH:
          return this.renderTemplateTag(node, await this.renderWith(processedNode, context));
        case TAGS.TREE:
          return this.renderTemplateTag(node, await this.renderTree(processedNode, context));
        case TAGS.CHILDREN:
          return this.renderTemplateTag(node, this.prepareTreeChildren(processedNode, context));
        case TAGS.INCLUDE:
          return this.renderTemplateTag(node, await this.renderInclude(processedNode, context));
        case TAGS.HTML:
          return this.renderTemplateTag(node, await this.renderHTML(processedNode, context));
        case TAGS.HOLE:
          return this.renderTemplateTag(node, await this.renderHole(processedNode, context));
        case TAGS.FILL:
          throw new Error(`${TAGS.FILL} must be a child of ${TAGS.INCLUDE}`);
        default:
          return false;
      }
    }

    // 非模板标签
    // console.log(`Not a template tag: ${node.tagName}`);
    return false;
  }

  /**
   * 将template标签标准化为传统标签格式
   * @param {Node} node - 原始节点
   * @return {Node|null} 标准化后的节点或null
   */
  normalizeTemplateNode(node) {
    // 检查节点是否存在以及是否具有必要的属性
    if (!node || !node.tagName) {
      return null;
    }

    // 处理template标签
    if (node.tagName === 'template' && node.attrs && Array.isArray(node.attrs)) {
      // 查找t-开头的属性
      const templateAttr = node.attrs.find(attr => attr.name && attr.name.startsWith('t-'));
      if (templateAttr && templateAttr.name) {
        // 获取对应的标签名（去掉t-前缀）
        const tagName = templateAttr.name;

        // 获取模板内容的子节点
        const childNodes = this.getChildNodes(node);

        // 创建标准化的节点
        return {
          ...node,
          tagName: tagName,
          childNodes: childNodes,
          attrs: node.attrs.filter(attr => attr && attr.name) // 保留所有有效属性，不做转换
        };
      }
    }

    // 对于非template标签，直接返回
    return node;
  }

  async parseElement(node, context) {
    // 检查节点是否存在
    if (!node) {
      return '';
    }

    // 处理htmlparser2的节点类型
    const nodeType = this.getNodeType(node);
    if (nodeType === 10) { // DOCUMENT_TYPE_NODE
      return node.raw || node.data || '';
    }

    try {
      switch (nodeType) {
        case 3: // TEXT_NODE
          const textContent = node.value || node.data || '';
          try {
            return runner.resolveExpression(textContent, context);
          } catch (e) {
            throw e;
          }
        case 8: // COMMENT_NODE
        case 4: // CDATA_SECTION_NODE
          return node.data || '';
      }

      const result = await this.renderTemplateTags(node, context)
      if (result !== false) {
        return result
      }

      // 检查是否为有效元素节点
      if (!this.isElementNode(node) || !node.tagName) {
        return '';
      }

      const {tagName} = node
      const childNodes = this.getChildNodes(node)

      let childrenElements = []
      if (childNodes && childNodes.length > 0) {
        childrenElements = await Promise.all(childNodes.map(async child => await this.parseElement(child, context)))
      }

      // 处理属性
      let attrsString = '';
      if (node.attrs && Array.isArray(node.attrs) && node.attrs.length > 0) {
        const attrsArray = [];

        for (const attr of node.attrs) {
          // 跳过无效属性
          if (!attr || !attr.name) continue;

          try {
            // 处理属性值中的表达式
            const processedValue = runner.resolveExpression(attr.value || '', context);
            // 转义引号以防止属性值中的引号破坏HTML结构
            const escapedValue = processedValue.replace(/"/g, '&quot;');
            attrsArray.push(`${attr.name}="${escapedValue}"`);
          } catch (e) {
            // 如果表达式处理失败，使用原始值
            const escapedValue = (attr.value || '').replace(/"/g, '&quot;');
            attrsArray.push(`${attr.name}="${escapedValue}"`);
          }
        }

        attrsString = attrsArray.join(' ');
      }

      // 使用模板字符串提高性能
      const lowerTagName = tagName.toLowerCase();
      // 检查是否为自闭合标签
      if (this.isSelfClosingTag(node)) {
        return attrsString
          ? `<${lowerTagName} ${attrsString}>`
          : `<${lowerTagName}>`;
      }
      return attrsString
        ? `<${lowerTagName} ${attrsString}>${childrenElements.join('')}</${lowerTagName}>`
        : `<${lowerTagName}>${childrenElements.join('')}</${lowerTagName}>`;
    } catch (e) {
      // 创建错误标识以防止重复显示
      const errorKey = `${e.message}-${node.startIndex || 0}-${node.endIndex || 0}`;

      // 如果错误已处理过，则添加标记但仍抛出
      if (this.errorCache.has(errorKey)) {
        // 为错误添加已处理标记，但仍然抛出以便上层处理
        e.alreadyProcessed = true;
        raiseTemplateError(this.options, node, e);
      }

      // 记录新错误并抛出
      this.errorCache.add(errorKey);
      raiseTemplateError(this.options, node, e);
    }
  }

  parseDOM(content, cache) {
    if (!cache) {
      // 直接使用htmlparser2解析
      const dom = this.parseWithHtmlParser2(content);
      // 修复自闭合模板标签的DOM结构
      this.fixSelfClosingTemplateTags(dom);
      return dom;
    }
    // 读取内容的md5
    const md5 = crypto.createHash('md5').update(content).digest('hex')
    if (md5 in Engine.DOM_CACHE) {
      return Engine.DOM_CACHE[md5]
    }
    const result = this.parseWithHtmlParser2(content);
    // 修复自闭合模板标签的DOM结构
    this.fixSelfClosingTemplateTags(result);
    return Engine.DOM_CACHE[md5] = result;
  }

  /**
   * 修复自闭合模板标签的DOM结构
   * 将本应为兄弟节点但被错误解析为子节点的元素移动到正确位置
   * @param {Array} nodes - DOM节点数组
   */
  fixSelfClosingTemplateTags(nodes) {
    if (!nodes || !Array.isArray(nodes)) {
      return;
    }

    // 定义应视为自闭合的模板标签
    const selfClosingTemplateTags = ['t-include', 't-hole'];

    // 遍历所有节点
    for (let i = 0; i < nodes.length; i++) {
      const node = nodes[i];

      // 递归处理子节点
      if (node.childNodes && node.childNodes.length > 0) {
        this.fixSelfClosingTemplateTags(node.childNodes);
      }

      // 检查当前节点是否为自闭合模板标签且有子节点
      if (node.tagName &&
          selfClosingTemplateTags.includes(node.tagName.toLowerCase()) &&
          node.childNodes &&
          node.childNodes.length > 0) {

        // 获取当前节点的父节点
        const parentNode = node.parentNode;
        if (parentNode && parentNode.childNodes) {
          // 找到当前节点在父节点中的位置
          const currentIndex = parentNode.childNodes.indexOf(node);
          if (currentIndex !== -1) {
            // 将子节点移到当前节点之后作为兄弟节点
            const childNodesToMove = node.childNodes.splice(0); // 清空并获取所有子节点
            // 更新这些节点的父节点引用
            childNodesToMove.forEach(child => {
              child.parentNode = parentNode;
            });
            // 插入到当前节点之后
            parentNode.childNodes.splice(currentIndex + 1, 0, ...childNodesToMove);
          }
        }
      }
    }
  }

  parseWithHtmlParser2(content) {
    const nodes = [];
    let currentNode = null;
    let stack = [];
    let textNodeBuffer = ''; // 用于缓冲文本内容

    // 重用文本节点对象以减少垃圾回收
    const textNodePrototype = {
      nodeName: '#text'
    };

    // 重用属性对象数组
    const attrPrototype = { name: '', value: '' };

    // 用于处理文本节点的辅助函数
    const flushText = () => {
      if (textNodeBuffer) {
        const textNode = new TemplateNode('text', {
          value: textNodeBuffer,
          parentNode: currentNode,
          startIndex: lastTextStartIndex,
          endIndex: lastTextEndIndex,
          sourceCodeLocation: {
            startOffset: lastTextStartIndex,
            endOffset: lastTextEndIndex
          }
        });

        if (currentNode) {
          currentNode.childNodes.push(textNode);
        } else {
          nodes.push(textNode);
        }
        textNodeBuffer = '';
      }
    };

    // 用于存储文本位置信息
    const textPositions = [];
    let lastTextStartIndex = 0;
    let lastTextEndIndex = 0;

    const parser = new Parser({
      onopentag(name, attribs) {
        // 在处理新标签前，先刷新文本缓冲区
        flushText();

        // 优化属性处理，避免创建中间数组
        const attrs = [];
        for (const key in attribs) {
          if (attribs.hasOwnProperty(key)) {
            const attr = Object.create(attrPrototype);
            attr.name = key;
            attr.value = attribs[key];
            attrs.push(attr);
          }
        }

        const node = new TemplateNode('element', {
          nodeName: name,
          tagName: name,
          attrs: attrs,
          childNodes: [],
          parentNode: currentNode,
          startIndex: parser.startIndex,
          endIndex: parser.endIndex,
          sourceCodeLocation: {
            startOffset: parser.startIndex,
            endOffset: parser.endIndex
          }
        });

        // 不需要特殊处理 template 标签，htmlparser2 会正常处理所有标签

        if (currentNode) {
          currentNode.childNodes.push(node);
          stack.push(currentNode);
        } else {
          nodes.push(node);
        }

        currentNode = node;
      },

      ontext(text) {
        // 累积文本内容而不是立即创建节点
        textNodeBuffer += text;

        // 为文本节点也保存位置信息
        if (parser) {
          textPositions.push({
            text: text,
            startIndex: parser.startIndex,
            endIndex: parser.endIndex
          });
        }
      },

      onclosetag(name) {
        // 在关闭标签前，先刷新文本缓冲区
        flushText();

        if (currentNode && currentNode.tagName === name) {
          if (stack.length > 0) {
            currentNode = stack.pop();
          } else {
            currentNode = null;
          }
        }
      },

      oncomment(data) {
        // 在处理注释前，先刷新文本缓冲区
        flushText();

        const node = new TemplateNode('comment', {
          nodeName: '#comment',
          data: data,
          parentNode: currentNode,
          startIndex: parser.startIndex,
          endIndex: parser.endIndex,
          sourceCodeLocation: {
            startOffset: parser.startIndex,
            endOffset: parser.endIndex
          }
        });

        if (currentNode) {
          currentNode.childNodes.push(node);
        } else {
          nodes.push(node);
        }
      },

      onprocessinginstruction(name, data) {
        // 处理指令可选处理
      },

      ondoctype(data) {
        const node = new TemplateNode('doctype', {
          nodeName: '#documentType',
          data: data,
          raw: '<!DOCTYPE ' + data + '>',
          startIndex: parser.startIndex,
          endIndex: parser.endIndex,
          sourceCodeLocation: {
            startOffset: parser.startIndex,
            endOffset: parser.endIndex
          }
        });
        nodes.push(node);
      }
    }, {
      xmlMode: false,
      decodeEntities: true,
      withStartIndices: true,
      withEndIndices: true
    });

    parser.write(content);
    parser.end();

    // 最后确保刷新任何剩余的文本
    flushText();

    return nodes;
  }

  async parseChildren(children, context) {
    // 对于少量子节点，使用串行处理以减少开销
    // 对于大量子节点，使用并行处理以提高性能
    // 根据实际情况调整阈值，对于IO密集型任务可以适当提高阈值
    const PARALLEL_THRESHOLD = 10;

    if (!children || children.length === 0) {
      return '';
    }

    // 对于单个子节点，直接处理避免数组操作开销
    if (children.length === 1) {
      return await this.parseElement(children[0], context);
    }

    let parsedChildren;
    if (children.length <= PARALLEL_THRESHOLD) {
      // 串行处理，减少Promise开销
      parsedChildren = new Array(children.length);
      for (let i = 0; i < children.length; i++) {
        parsedChildren[i] = await this.parseElement(children[i], context);
      }
    } else {
      // 并行处理，提高大规模节点处理效率
      // 使用Promise.allSettled确保即使某个节点处理失败也不会影响其他节点
      const results = await Promise.allSettled(
        children.map(element => this.parseElement(element, context))
      );

      // 过滤成功的节点结果
      parsedChildren = results
        .filter(result => result.status === 'fulfilled')
        .map(result => result.value);
    }

    // 使用更高效的字符串连接方式
    let result = '';
    for (let i = 0; i < parsedChildren.length; i++) {
      result += parsedChildren[i];
    }
    return result;
  }

  /**
   * 渲染 For 结构，包括 for...in 和 for...of
   * @param node
   * @param context
   * @return {string}
   */
  async renderFor(node, context) {
    // 检查节点是否存在
    if (!node) {
      return '';
    }

    const childNodes = this.getChildNodes(node)
    // 在htmlparser2中，属性是通过attrs访问的
    const onAttr = this.findAttribute(node, 'on');
    if (!onAttr) {
      throw new Error(`Missing attribute "on" for ${TAGS.FOR}`)
    }

    // 检查表达式是否存在
    const expression = onAttr.value
    if (!expression || typeof expression !== 'string') {
      throw new Error(`Invalid ${TAGS.FOR} expression: ${expression}`);
    }

    // console.log('Processing FOR expression:', expression);

    // array:
    // for item of array
    // for item, index of array
    // for item of 10
    // for item of 1-10
    // object:
    // for item in object
    // for value, key in object

    // 解析表达式，不使用正则表达式
    let value, key, operator, data, range;

    // 查找操作符
    const inIndex = expression.indexOf(' in ');
    const ofIndex = expression.indexOf(' of ');

    if (inIndex !== -1 && (ofIndex === -1 || inIndex < ofIndex)) {
      operator = 'in';
    } else if (ofIndex !== -1 && (inIndex === -1 || ofIndex < inIndex)) {
      operator = 'of';
    } else {
      throw new Error(`Invalid ${TAGS.FOR} expression: ${expression}`);
    }

    // console.log('Operator:', operator);

    const operatorIndex = operator === 'in' ? inIndex : ofIndex;

    // 解析左侧的变量声明
    const leftPart = expression.substring(0, operatorIndex).trim();
    if (!leftPart) {
      throw new Error(`Invalid ${TAGS.FOR} expression: ${expression}`);
    }

    const parts = leftPart.split(',').map(part => part.trim());

    if (parts.length === 1) {
      // 只有一个变量: for item in object 或 for item of array
      value = parts[0];
      key = null;
    } else if (parts.length === 2) {
      // 两个变量: for value, key in object 或 for item, index of array
      value = parts[0];
      key = parts[1];
    } else {
      throw new Error(`Invalid ${TAGS.FOR} expression: ${expression}`);
    }

    // console.log('Value variable:', value);
    // console.log('Key variable:', key);

    // 检查变量名是否有效
    if (!value || !/^[$a-zA-Z_][$0-9a-zA-Z_]*$/.test(value)) {
      throw new Error(`Invalid variable name in ${TAGS.FOR} expression: ${value}`);
    }

    if (key && !/^[$a-zA-Z_][$0-9a-zA-Z_]*$/.test(key)) {
      throw new Error(`Invalid key name in ${TAGS.FOR} expression: ${key}`);
    }

    // 解析右侧的数据源
    const rightPart = expression.substring(operatorIndex + operator.length + 1).trim();
    if (!rightPart) {
      throw new Error(`Invalid ${TAGS.FOR} expression: ${expression}`);
    }

    // console.log('Data source:', rightPart);

    // 检查是否是范围表达式 (仅适用于 of 操作符)
    if (operator === 'of' && /^\d+(-\d+)?$/.test(rightPart)) {
      range = rightPart;
      data = null;
    } else {
      // 检查是否是有效的变量名
      if (!/^[$a-zA-Z_][$0-9a-zA-Z_.]*$/.test(rightPart)) {
        throw new Error(`Invalid ${TAGS.FOR} expression: ${expression}`);
      }
      data = rightPart;
      range = null;
    }

    // continue 条件
    const continueOn = this.getAttributeValue(node, 'continue')
    // break 条件
    const breakOn = this.getAttributeValue(node, 'break')

    let loopContext
    if (operator === 'of') {
      // 步长
      const stepAttr = this.findAttribute(node, 'step');
      const step = stepAttr ? parseInt(stepAttr.value) : 1
      if (!step || step < 0) {
        throw new Error(`Invalid "step" value of ${TAGS.FOR}: ${step}`)
      }
      // console.log('Calling runForOf with:', { value, key, data, range, step, continueOn, breakOn });
      loopContext = runner.runForOf(context, {
        value,
        key,
        data,
        range,
        step,
        continueOn,
        breakOn
      })
    } else if (operator === 'in') {
      // console.log('Calling runForIn with:', { value, key, data, continueOn, breakOn });
      loopContext = runner.runForIn(context, {
        value,
        key,
        data,
        continueOn,
        breakOn
      })
    }

    // console.log('Loop context result:', loopContext);

    // 检查loopContext是否存在
    if (!loopContext || !Array.isArray(loopContext)) {
      return '';
    }

    const result = []

    for (const item of loopContext) {
      const itemScope = scope.merge(item, context)
      const parsedChildren = await this.parseChildren(childNodes, itemScope)
      result.push(parsedChildren)
    }
    return result.join('')
  }

  /**
   * 查找下一个条件语句节点
   * @param {Node} node - 当前节点
   * @param {Array<string>} targetTags - 目标标签名数组
   * @return {Node|null} 找到的节点或null
   */
  findNextSiblingWithTag(node, targetTags) {
    const parentNode = node.parentNode
    if (parentNode && parentNode.childNodes) {
      const currentIndex = parentNode.childNodes.indexOf(node)
      // console.log(`Finding next sibling for ${node.tagName} at index ${currentIndex} among ${parentNode.childNodes.length} siblings`);
      if (currentIndex !== -1 && currentIndex < parentNode.childNodes.length - 1) {
        const nextNode = parentNode.childNodes[currentIndex + 1]
        // console.log(`Next sibling is ${nextNode.tagName}`);
        // 由于节点已经被标准化，我们只需要检查标签名
        if (nextNode && nextNode.tagName && targetTags.includes(nextNode.tagName)) {
          // console.log(`Found target tag ${nextNode.tagName}`);
          return nextNode
        } else {
          // console.log(`Next sibling ${nextNode.tagName} is not in target tags [${targetTags.join(', ')}]`);
        }
      } else {
        // console.log(`No next sibling found, currentIndex: ${currentIndex}, length: ${parentNode.childNodes.length}`);
      }
    } else {
      // console.log(`No parent node or childNodes found`);
    }
    return null
  }

  /**
   * 查找前面的条件语句节点
   * @param {Node} node - 当前节点
   * @param {Array<string>} targetTags - 目标标签名数组
   * @return {Node|null} 找到的节点或null
   */
  findPrevSiblingWithTag(node, targetTags) {
    const parentNode = node.parentNode
    if (parentNode && parentNode.childNodes) {
      const currentIndex = parentNode.childNodes.indexOf(node)
      if (currentIndex > 0) {
        // 查找前面的兄弟节点
        for (let i = currentIndex - 1; i >= 0; i--) {
          const prevNode = parentNode.childNodes[i]
          // 由于节点已经被标准化，我们只需要检查标签名
          if (prevNode && prevNode.tagName && targetTags.includes(prevNode.tagName)) {
            return prevNode
          }
          // 如果遇到不是条件语句的元素节点，则停止检查
          if (prevNode && prevNode.tagName && !targetTags.includes(prevNode.tagName)) {
            break
          }
        }
      }
    }
    return null
  }

  /**
   * 查找节点的指定属性
   * @param {Node} node - 节点（htmlparser2节点或TemplateNode）
   * @param {string} attrName - 属性名
   * @return {Object|null} 属性对象或null
   */
  findAttribute(node, attrName) {
    // 对于TemplateNode实例
    if (node instanceof TemplateNode) {
      if (!node.attrs || !Array.isArray(node.attrs)) {
        return null;
      }
      return node.attrs.find(attr => attr.name === attrName) || null;
    }

    // 对于传统的htmlparser2节点
    if (!node.attrs || !Array.isArray(node.attrs)) {
      return null;
    }
    return node.attrs.find(attr => attr.name === attrName) || null;
  }

  /**
   * 获取节点的指定属性值
   * @param {Node} node - 节点（htmlparser2节点或TemplateNode）
   * @param {string} attrName - 属性名
   * @param {string} defaultValue - 默认值
   * @return {string} 属性值或默认值
   */
  getAttributeValue(node, attrName, defaultValue = '') {
    const attr = this.findAttribute(node, attrName);
    return attr ? attr.value : defaultValue;
  }

  async renderCondition(node, context) {
    // 检查节点是否存在
    if (!node) {
      return '';
    }

    const {attrs, childNodes} = node
    // 在htmlparser2中，属性是通过attrs访问的
    const onAttr = this.findAttribute(node, 'on');
    if (!onAttr) {
      throw new Error('Missing "on" attribute');
    }

    // 检查表达式是否存在
    const expression = onAttr.value;
    if (!expression && expression !== '') {
      throw new Error('Invalid "on" attribute value');
    }

    let result;
    try {
      result = runner.getExpressionValue(context, expression)
    } catch (e) {
      // 无论debug模式如何，都应抛出异常以确保错误的一致性处理
      // 这些异常最终会被HttpResponse.serverError捕获并根据debug模式决定显示方式
      throw e;
    }

    // console.log(`Processing condition for ${node.tagName} with expression "${expression}", result: ${result}`);

    // 给否则条件设置值
    const nextNode = this.findNextSiblingWithTag(node, [TAGS.ELSE, TAGS.ELIF])
    if (nextNode) {
      // console.log(`Setting __prev_condition_result__ on ${nextNode.tagName} to ${result}`);
      nextNode.__prev_condition_result__ = node.__prev_condition_result__ || result
    } else {
      // console.log(`No next sibling condition node found for ${node.tagName}`);
    }

    if (!result) {
      return this.options.debug ? '<!-- FALSE -->' : ''
    }

    return await this.parseChildren(childNodes, context)
  }

  renderIf(node, context) {
    // console.log(`Rendering IF node: ${node.tagName}`);
    // 在htmlparser2中，属性是通过attrs访问的
    if (!this.findAttribute(node, 'on')) {
      throw new Error(`Missing attribute "on" for ${TAGS.IF}`)
    }
    return this.renderCondition(node, context)
  }

  renderElif(node, context) {
    // 在htmlparser2中，属性是通过attrs访问的
    if (!this.findAttribute(node, 'on')) {
      throw new Error(`Missing attribute "on" for ${TAGS.ELIF}`)
    }

    // 检查前面是否有条件语句
    const prevNode = this.findPrevSiblingWithTag(node, [TAGS.IF, TAGS.ELIF])
    const hasPrevCondition = !!prevNode

    if (!hasPrevCondition) {
      throw new Error(`${TAGS.ELIF} must behind ${TAGS.IF} or ${TAGS.ELIF}`)
    }

    return this.renderCondition(node, context)
  }

  async renderElse(node, context) {
    // 检查前面是否有条件语句
    const prevNode = this.findPrevSiblingWithTag(node, [TAGS.IF, TAGS.ELIF])
    const hasPrevCondition = !!prevNode

    if (!hasPrevCondition) {
      throw new Error(`${TAGS.ELSE} must behind ${TAGS.IF} or ${TAGS.ELIF}`)
    }

    // 获取前面条件语句的结果
    let prevConditionResult = false
    if (prevNode) {
      // 注意：在实际应用中，我们需要从前面节点的执行结果中获取这个值
      // 这里我们简化处理，假设前面的条件语句已经执行过了
      prevConditionResult = prevNode.__prev_condition_result__ || false
    }

    // console.log(`Processing ELSE, prevConditionResult: ${prevConditionResult}`);

    if (prevConditionResult) {
      return this.options.debug ? '<!-- FALSE -->' : ''
    }

    return await this.parseChildren(node.childNodes, context)
  }

  /**
   * 渲染 with 语法
   * @param node
   * @param context
   */
  async renderWith(node, context) {
    // 检查节点是否存在
    if (!node) {
      return '';
    }

    const {attrs} = node
    const childNodes = this.getChildNodes(node)
    const alias = Object.create(null)

    if (!attrs || !attrs.length) {
      throw new Error(`Must specify at least one attribute for ${TAGS.WITH}`)
    }

    // 检查每个属性
    for (const attr of attrs) {
      // 检查属性是否存在且具有必要的字段
      if (!attr || !attr.name || typeof attr.name !== 'string') {
        continue; // 跳过无效属性
      }

      // 检查属性值是否存在
      if (!attr.value && attr.value !== '') {
        alias[attr.name] = undefined;
        continue;
      }

      try {
        alias[attr.name] = runner.runCode(`return ${attr.value}`, context)
      } catch (e) {
        // 如果表达式执行失败，使用原始值
        alias[attr.name] = attr.value;
      }
    }

    // 为with块创建新的作用域
    const withScope = scope.merge(alias, context)
    return await this.parseChildren(childNodes, withScope)
  }

  /**
   * 渲染 tree 语法
   * @param node
   * @param context
   */
  async renderTree(node, context) {
    // 检查节点是否存在
    if (!node) {
      return '';
    }

    const childNodes = this.getChildNodes(node)
    // 检查子节点是否存在
    if (!childNodes || !Array.isArray(childNodes)) {
      return '';
    }

    // 在htmlparser2中，属性是通过attrs访问的
    const onAttr = this.findAttribute(node, 'on');
    if (!onAttr) {
      throw new Error(`Missing attribute "on" for ${TAGS.TREE}`)
    }

    const expression = onAttr.value
    // 检查表达式是否存在
    if (!expression || typeof expression !== 'string') {
      throw new Error(`Invalid ${TAGS.TREE} expression: ${expression}`);
    }

    // 树数据的变量名称与树项的变量名称
    const parts = expression.split(' as ')
    if (parts.length !== 2) {
      throw new Error(`Invalid ${TAGS.TREE} expression: ${expression}`);
    }

    const treeName = parts[0].trim()
    const varName = parts[1].trim()

    // 检查变量名是否有效
    if (!treeName || !/^[$a-zA-Z_][$0-9a-zA-Z_.]*$/.test(treeName)) {
      throw new Error(`Invalid tree name in ${TAGS.TREE} expression: ${treeName}`);
    }

    if (!varName || !/^[$a-zA-Z_][$0-9a-zA-Z_]*$/.test(varName)) {
      throw new Error(`Invalid variable name in ${TAGS.TREE} expression: ${varName}`);
    }

    // 使用Scope的get方法获取treeData
    let treeData = context.get(treeName)
    if (!Array.isArray(treeData)) {
      throw new Error(`Data must be an Array for ${TAGS.TREE}: ${treeName}`)
    }

    const treeId = crypto.randomUUID ? crypto.randomUUID() : `${new Date().getTime()}${Math.round(Math.random() * 1000000)}`

    this.TREE_CACHE[treeId] = {
      children: childNodes,
      varName
    }

    const result = await this.renderTreeChildren(treeData, treeId, context)

    delete this.TREE_CACHE[treeId]

    return result
  }

  async renderTreeChildren(data, treeId, context) {
    const {children, varName} = this.TREE_CACHE[treeId]
    const renderedItems = await Promise.all(data.map(async item => {
      // 为tree的每个项创建新的作用域
      const itemScope = context.createChild({
        __tree_id__: treeId,
        [varName]: item
      });
      return await this.parseChildren(children, itemScope)
    }))
    return renderedItems.join('')
  }

  /**
   *
   * @param {Node} node
   * @param context
   * @return {string|Promise<*>}
   */
  prepareTreeChildren(node, context) {
    const treeId = context.get('__tree_id__')
    const field = this.getAttributeValue(node, 'field', 'children')
    const {varName} = this.TREE_CACHE[treeId]
    // 使用Scope的get方法获取变量
    const currentItem = context.get(varName)
    const data = currentItem[field]
    // 没有子元素了
    if (!data) {
      return ''
    }
    return this.renderTreeChildren(data, treeId, context)
  }

  /**
   *
   * @param node
   * @param context
   * @return {*}
   */
  async renderInclude(node, context) {
    // 检查节点是否存在
    if (!node) {
      return '';
    }

    // 调试信息
    // console.log('Processing t-include node:', node);

    // 检查是否为自闭合标签
    const isSelfClosing = this.isSelfClosingTag(node);

    const childNodes = this.getChildNodes(node)
    // 避免污染父级
    context = {
      ...context,
      // 存放 hole 的集合
      __include_holes__: Object.create(null),
      // 存放 fill 的集合
      __include_fills__: Object.create(null)
    }

    // 收集 fills (仅当不是自闭合标签时)
    if (!isSelfClosing && childNodes && Array.isArray(childNodes) && childNodes.length > 0) {
      await Promise.all(childNodes.map(async child => {
        // 检查子节点是否存在
        if (!child) {
          return;
        }

        const tagName = child.tagName
        const childNodes = this.getChildNodes(child)
        const isElement = this.isElementNode(child)

        if (!isElement) {
          return
        }
        if (tagName !== TAGS.FILL) {
          // t-include 可以包含非 t-fill 元素，但应该忽略它们而不是报错
          return
        }
        // 在htmlparser2中，属性是通过attrs访问的
        const name = this.getAttributeValue(child, 'name')
        if (name in context.__include_fills__) {
          if (name === '') {
            raiseTemplateError(this.options, child, new Error(`Default ${TAGS.FILL} can only appear once`))
          }
          raiseTemplateError(this.options, child, new Error(`${TAGS.FILL} name must be unique: ${name}`))
        }
        context.__include_fills__[name] = null
        context.__include_fills__[name] = this.renderTemplateTag(child, await this.parseChildren(childNodes, context))
      }))
    }


    // 在htmlparser2中，属性是通过attrs访问的
    const fileAttr = this.findAttribute(node, 'file');
    if (!fileAttr) {
      throw new Error(`Missing attribute "file" for ${TAGS.INCLUDE}`)
    }

    // 检查文件路径是否存在
    if (!fileAttr.value || typeof fileAttr.value !== 'string') {
      throw new Error(`Invalid file path for ${TAGS.INCLUDE}`)
    }

    // 检查选项中是否有文件名
    if (!this.options || !this.options.filename) {
      throw new Error(`Missing filename in options for ${TAGS.INCLUDE}`)
    }

    // 修正相对路径解析逻辑
    const file = path.resolve(path.dirname(this.options.filename), fileAttr.value)

    let buffer;
    try {
      // 读取包含的文件内容
      buffer = await util.promisify(fs.readFile)(file, {
        flag: 'r'
      })
    } catch (e) {
      throw new Error(`Cannot read file for ${TAGS.INCLUDE}: ${file} - ${e.message}`)
    }

    // 检查缓冲区是否存在
    if (!buffer) {
      return '';
    }

    // 直接解析并渲染文件内容，而不是使用render函数
    // 这样可以避免渲染整个HTML文档结构
    const fileContent = buffer.toString('utf-8');
    // console.log('File content to parse:', fileContent);
    const document = this.parseWithHtmlParser2(fileContent);

    // 查找body、head节点并渲染相应内容
    let bodyNode = null;
    let headNode = null;
    let htmlNode = null;
    const findSpecialNodes = (node) => {
      // 检查节点是否存在
      if (!node) {
        return;
      }

      if (node.tagName === 'body') {
        bodyNode = node;
        return;
      }

      if (node.tagName === 'head') {
        headNode = node;
        return;
      }

      if (node.tagName === 'html') {
        htmlNode = node;
      }

      if (node.childNodes) {
        for (const child of node.childNodes) {
          findSpecialNodes(child);
        }
      }
    };

    // document 是一个节点数组，不是单个节点对象
    // 遍历数组中的每个节点来查找特殊节点
    for (const node of document) {
      findSpecialNodes(node);
    }

    // 调试信息
    // console.log('Found nodes - bodyNode:', !!bodyNode, 'headNode:', !!headNode, 'htmlNode:', !!htmlNode);
    // console.log('Document length:', document.length);
    // if (document.length > 0) {
    //   console.log('First element:', document[0] ? document[0].tagName : 'none');
    // }

    // 如果找到了body节点，只渲染body内的内容
    if (bodyNode && bodyNode.childNodes) {
      // console.log('Rendering body node children');
      const result = await this.parseChildren(bodyNode.childNodes, context);
      // console.log('Body node result:', result);
      return result;
    }

    // 如果找到了head节点，只渲染head内的内容
    if (headNode && headNode.childNodes) {
      // console.log('Rendering head node children');
      const result = await this.parseChildren(headNode.childNodes, context);
      // console.log('Head node result:', result);
      return result;
    }

    // 如果找到了html节点，渲染html节点内的所有内容
    if (htmlNode && htmlNode.childNodes) {
      // console.log('Rendering html node children');
      const result = await this.parseChildren(htmlNode.childNodes, context);
      // console.log('HTML node result:', result);
      return result;
    }

    // 如果没有找到特殊的节点，渲染整个文档节点数组
    if (document.length > 0) {
      // console.log('Rendering document elements');
      const result = await this.parseChildren(document, context);
      // console.log('Document elements result:', result);
      return result;
    }

    // 即使document为空，也要返回空字符串而不是直接返回
    // console.log('Returning empty string');
    return '';
  }

  /**
   *
   * @param node
   * @param context
   * @return {*}
   */
  async renderHole(node, context) {
    // 检查节点是否存在
    if (!node) {
      return '';
    }

    const childNodes = this.getChildNodes(node)
    // 在htmlparser2中，属性是通过attrs访问的
    const name = this.getAttributeValue(node, 'name')

    // 检查上下文是否存在
    if (!context) {
      throw new Error('Context is not defined for renderHole')
    }

    // 检查包含孔洞的集合是否存在
    if (!context.__include_holes__) {
      context.__include_holes__ = Object.create(null)
    }

    // 出现多次
    if (name in context.__include_holes__) {
      if (name === '') {
        throw new Error(`Default ${TAGS.HOLE} can only appear once`)
      }

      throw new Error(`${TAGS.HOLE} name must be unique: ${name}`)
    }

    context.__include_holes__[name] = Object.create(null)

    // 检查包含填充的集合是否存在
    if (!context.__include_fills__) {
      context.__include_fills__ = Object.create(null)
    }

    if (context.__include_fills__[name]) {
      return context.__include_fills__[name]
    }
    return this.parseChildren(childNodes, context)
  }

  /**
   *
   * @param node
   * @param context
   * @return {*}
   */
  async renderHTML(node, context) {
    // 检查节点是否存在
    if (!node) {
      return '';
    }

    const childNodes = this.getChildNodes(node)

    // 为HTML块创建新的作用域并设置__useRawHTML标志
    const htmlScope = context.createChild({
      __useRawHTML: true
    });

    return await this.parseChildren(childNodes, htmlScope)
  }
}

/**
 *
 * @param filename
 * @param {{}} context
 * @param {{}} options
 * @param {boolean} [options.cache=false]
 * @param {boolean} [options.debug=false]
 * @return {Promise<string>}
 */
async function render(filename, context, options) {
  // 获取绝对路径
  filename = path.resolve(filename)
  const buffer = await util.promisify(fs.readFile)(filename, {
    flag: 'r'
  })

  const engine = new Engine(buffer.toString('utf-8'), context, {
    filename: filename,
    cache: true,
    debug: false,
    ...options
  })
  return await engine.render()
}

module.exports = {
  render
}
