/**
 * 自定义模板节点类，用于更好地描述和管理模板节点
 */
class TemplateNode {
  /**
   * 创建一个新的模板节点
   * @param {string} type - 节点类型
   * @param {Object} options - 节点选项
   */
  constructor(type, options = {}) {
    this.type = type;
    this.nodeName = options.nodeName || '';
    this.tagName = options.tagName || '';
    this.attrs = options.attrs || [];
    this.childNodes = options.childNodes || [];
    this.parentNode = options.parentNode || null;
    this.data = options.data || '';
    this.value = options.value || '';
    this.raw = options.raw || '';

    // 位置信息
    this.startIndex = options.startIndex || 0;
    this.endIndex = options.endIndex || 0;
    this.sourceCodeLocation = options.sourceCodeLocation || {
      startOffset: this.startIndex,
      endOffset: this.endIndex
    };

    // 其他自定义属性
    this.customProperties = options.customProperties || {};
  }

  /**
   * 获取节点的行号和列号信息
   * @param {string} fileContent - 文件内容，用于计算行号
   * @return {{startLine: number, startCol: number, endLine: number, endCol: number}}
   */
  getPositionInfo(fileContent) {
    if (!fileContent || typeof fileContent !== 'string') {
      return {
        startLine: 0,
        startCol: 0,
        endLine: 0,
        endCol: 0
      };
    }

    const startInfo = this.getPositionFromOffset(fileContent, this.startIndex);
    const endInfo = this.getPositionFromOffset(fileContent, this.endIndex);

    return {
      startLine: startInfo.line,
      startCol: startInfo.column,
      endLine: endInfo.line,
      endCol: endInfo.column
    };
  }

  /**
   * 从字符偏移量计算行号和列号
   * @param {string} content - 源代码内容
   * @param {number} offset - 字符偏移量
   * @return {{line: number, column: number}} 行号和列号（从1开始计数）
   */
  getPositionFromOffset(content, offset) {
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
   * 添加子节点
   * @param {TemplateNode} childNode - 子节点
   */
  appendChild(childNode) {
    if (childNode instanceof TemplateNode) {
      childNode.parentNode = this;
      this.childNodes.push(childNode);
    }
  }

  /**
   * 移除子节点
   * @param {TemplateNode} childNode - 要移除的子节点
   * @return {boolean} 是否成功移除
   */
  removeChild(childNode) {
    const index = this.childNodes.indexOf(childNode);
    if (index !== -1) {
      this.childNodes.splice(index, 1);
      childNode.parentNode = null;
      return true;
    }
    return false;
  }

  /**
   * 获取节点的文本内容
   * @return {string} 节点的文本内容
   */
  getTextContent() {
    if (this.type === 'text') {
      return this.value || this.data || '';
    }

    if (this.type === 'comment') {
      return this.data || '';
    }

    if (this.type === 'element') {
      return this.childNodes.map(child => child.getTextContent()).join('');
    }

    return '';
  }

  /**
   * 查找具有指定属性的子节点
   * @param {string} attrName - 属性名
   * @param {string} attrValue - 属性值
   * @return {TemplateNode[]} 匹配的节点数组
   */
  findNodesByAttribute(attrName, attrValue) {
    let results = [];

    // 检查当前节点
    if (this.attrs && Array.isArray(this.attrs)) {
      const attr = this.attrs.find(a => a.name === attrName);
      if (attr && attr.value === attrValue) {
        results.push(this);
      }
    }

    // 递归检查子节点
    if (this.childNodes && Array.isArray(this.childNodes)) {
      for (const child of this.childNodes) {
        if (child instanceof TemplateNode) {
          results = results.concat(child.findNodesByAttribute(attrName, attrValue));
        }
      }
    }

    return results;
  }

  /**
   * 克隆节点
   * @param {boolean} deep - 是否深度克隆（包括子节点）
   * @return {TemplateNode} 克隆的节点
   */
  cloneNode(deep = false) {
    const cloned = new TemplateNode(this.type, {
      nodeName: this.nodeName,
      tagName: this.tagName,
      attrs: [...this.attrs],
      data: this.data,
      value: this.value,
      raw: this.raw,
      startIndex: this.startIndex,
      endIndex: this.endIndex,
      sourceCodeLocation: { ...this.sourceCodeLocation },
      customProperties: { ...this.customProperties }
    });

    if (deep && this.childNodes && Array.isArray(this.childNodes)) {
      for (const child of this.childNodes) {
        if (child instanceof TemplateNode) {
          const clonedChild = child.cloneNode(true);
          clonedChild.parentNode = cloned;
          cloned.childNodes.push(clonedChild);
        }
      }
    }

    return cloned;
  }

  /**
   * 转换为字符串表示
   * @return {string} 节点的字符串表示
   */
  toString() {
    switch (this.type) {
      case 'text':
        return `Text: ${this.value || this.data}`;
      case 'comment':
        return `Comment: ${this.data}`;
      case 'element':
        return `Element: <${this.tagName}>`;
      case 'doctype':
        return `Doctype: ${this.data}`;
      default:
        return `Unknown: ${this.nodeName}`;
    }
  }

  /**
   * 检查节点是否为纯空白文本节点
   * @return {boolean} 是否为纯空白文本节点
   */
  isWhitespaceTextNode() {
    // 只有文本节点才可能是空白节点
    if (this.type !== 'text') {
      return false;
    }

    // 获取文本内容
    const textContent = this.value || this.data || '';

    // 检查是否只包含空白字符（空格、制表符、换行符等）
    return /^\s*$/.test(textContent);
  }

  /**
   * 获取下一个元素兄弟节点（跳过空白文本节点）
   * @return {TemplateNode|null} 下一个元素兄弟节点或null
   */
  getNextElementSibling() {
    if (!this.parentNode || !this.parentNode.childNodes) {
      return null;
    }

    const siblings = this.parentNode.childNodes;
    const currentIndex = siblings.indexOf(this);

    if (currentIndex === -1 || currentIndex >= siblings.length - 1) {
      return null;
    }

    // 查找下一个非空白的元素节点
    for (let i = currentIndex + 1; i < siblings.length; i++) {
      const sibling = siblings[i];

      // 如果是TemplateNode实例
      if (sibling instanceof TemplateNode) {
        // 跳过空白文本节点
        if (sibling.type === 'text' && sibling.isWhitespaceTextNode()) {
          continue;
        }

        // 返回元素节点
        if (sibling.type === 'element') {
          return sibling;
        }

        // 对于非空白文本节点或其他类型的节点，停止查找
        if (sibling.type === 'text' || sibling.type === 'comment') {
          // 如果是非空白文本节点，也认为是有效的兄弟节点
          if (sibling.type === 'text' && !sibling.isWhitespaceTextNode()) {
            return sibling;
          }
          // 注释节点和其他类型的节点也停止查找
          break;
        }
      }
    }

    return null;
  }

  /**
   * 获取上一个元素兄弟节点（跳过空白文本节点）
   * @return {TemplateNode|null} 上一个元素兄弟节点或null
   */
  getPreviousElementSibling() {
    if (!this.parentNode || !this.parentNode.childNodes) {
      return null;
    }

    const siblings = this.parentNode.childNodes;
    const currentIndex = siblings.indexOf(this);

    if (currentIndex <= 0) {
      return null;
    }

    // 查找上一个非空白的元素节点
    for (let i = currentIndex - 1; i >= 0; i--) {
      const sibling = siblings[i];

      // 如果是TemplateNode实例
      if (sibling instanceof TemplateNode) {
        // 跳过空白文本节点
        if (sibling.type === 'text' && sibling.isWhitespaceTextNode()) {
          continue;
        }

        // 返回元素节点
        if (sibling.type === 'element') {
          return sibling;
        }

        // 对于非空白文本节点或其他类型的节点，停止查找
        if (sibling.type === 'text' || sibling.type === 'comment') {
          // 如果是非空白文本节点，也认为是有效的兄弟节点
          if (sibling.type === 'text' && !sibling.isWhitespaceTextNode()) {
            return sibling;
          }
          // 注释节点和其他类型的节点也停止查找
          break;
        }
      }
    }

    return null;
  }

  /**
   * 查找下一个具有指定标签名的兄弟节点（跳过空白文本节点）
   * @param {Array<string>} targetTags - 目标标签名数组
   * @return {TemplateNode|null} 找到的节点或null
   */
  findNextSiblingWithTag(targetTags) {
    let nextSibling = this.getNextElementSibling();

    while (nextSibling) {
      // 检查标签名是否匹配
      if (nextSibling.tagName && targetTags.includes(nextSibling.tagName)) {
        return nextSibling;
      }

      // 继续查找下一个兄弟节点
      nextSibling = nextSibling.getNextElementSibling();
    }

    return null;
  }

  /**
   * 查找上一个具有指定标签名的兄弟节点（跳过空白文本节点）
   * @param {Array<string>} targetTags - 目标标签名数组
   * @return {TemplateNode|null} 找到的节点或null
   */
  findPreviousSiblingWithTag(targetTags) {
    let prevSibling = this.getPreviousElementSibling();

    while (prevSibling) {
      // 检查标签名是否匹配
      if (prevSibling.tagName && targetTags.includes(prevSibling.tagName)) {
        return prevSibling;
      }

      // 继续查找上一个兄弟节点
      prevSibling = prevSibling.getPreviousElementSibling();
    }

    return null;
  }
}

module.exports = TemplateNode;