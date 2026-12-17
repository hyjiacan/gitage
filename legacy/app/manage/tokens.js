const Storage = require('./storage');

// 默认存储名称
const DEFAULT_STORE_NAME = 'tokens';

/**
 * Token 实体类
 */
class Token {
  constructor(url, username, token, enabled = true, id = null) {
    this.id = id || this.generateId();
    this.url = url;
    this.username = username;
    this.token = token;
    this.enabled = enabled;
    this.createdAt = new Date().toISOString();
    this.updatedAt = new Date().toISOString();
  }

  /**
   * 生成唯一 ID
   */
  generateId() {
    return Date.now().toString(36) + Math.random().toString(36).substring(2);
  }

  /**
   * 更新时间戳
   */
  updateTimestamp() {
    this.updatedAt = new Date().toISOString();
  }
}

/**
 * Token 管理类
 */
class TokenManager {
  /**
   * 构造函数
   * @param {Storage} storage - 存储实例（可选）
   * @param {string} storeName - 存储名称（可选）
   */
  constructor(storage = null, storeName = DEFAULT_STORE_NAME) {
    this.storage = storage || new Storage();
    this.storeName = storeName;
    this.tokens = [];
    this.loadTokens();
  }

  /**
   * 从存储加载 tokens
   */
  loadTokens() {
    try {
      this.tokens = this.storage.load(this.storeName, []);
    } catch (error) {
      console.error('Failed to load tokens:', error);
      this.tokens = [];
    }
  }

  /**
   * 将 tokens 保存到存储
   */
  saveTokens() {
    try {
      return this.storage.save(this.storeName, this.tokens);
    } catch (error) {
      console.error('Failed to save tokens:', error);
      return false;
    }
  }

  /**
   * 验证 token 数据
   */
  validateTokenData(url, username, token) {
    if (!url || !username || !token) {
      throw new Error('URL, username and token are required');
    }

    // 验证 URL 格式
    try {
      new URL(url);
    } catch (e) {
      throw new Error('Invalid URL format');
    }

    return true;
  }

  /**
   * 添加新的 token
   */
  addToken(url, username, token) {
    this.validateTokenData(url, username, token);

    // 检查是否已存在相同的 URL 和用户名组合
    const existingToken = this.tokens.find(t => t.url === url && t.username === username);
    if (existingToken) {
      throw new Error('Token with the same URL and username already exists');
    }

    const newToken = new Token(url, username, token);
    this.tokens.push(newToken);

    if (this.saveTokens()) {
      return newToken;
    } else {
      throw new Error('Failed to save token');
    }
  }

  /**
   * 获取所有 tokens
   */
  getAllTokens() {
    return [...this.tokens];
  }

  /**
   * 根据 ID 查找 token
   */
  getTokenById(id) {
    return this.tokens.find(token => token.id === id);
  }

  /**
   * 根据 URL 和用户名查找 token
   */
  getTokenByUrlAndUsername(url, username) {
    return this.tokens.find(token => token.url === url && token.username === username);
  }

  /**
   * 编辑 token
   */
  editToken(id, url, username, token, enabled) {
    const existingToken = this.getTokenById(id);
    if (!existingToken) {
      throw new Error('Token not found');
    }

    // 如果 URL 或用户名被修改，检查是否与其他 token 冲突
    if ((url && url !== existingToken.url) || (username && username !== existingToken.username)) {
      const newUrl = url || existingToken.url;
      const newUsername = username || existingToken.username;
      const conflictToken = this.tokens.find(t =>
        t.id !== id && t.url === newUrl && t.username === newUsername
      );

      if (conflictToken) {
        throw new Error('Token with the same URL and username already exists');
      }
    }

    // 更新字段
    if (url !== undefined) existingToken.url = url;
    if (username !== undefined) existingToken.username = username;
    if (token !== undefined) existingToken.token = token;
    if (enabled !== undefined) existingToken.enabled = enabled;

    existingToken.updateTimestamp();

    if (this.saveTokens()) {
      return existingToken;
    } else {
      throw new Error('Failed to save token');
    }
  }

  /**
   * 删除 token
   */
  deleteToken(id) {
    const index = this.tokens.findIndex(token => token.id === id);
    if (index === -1) {
      throw new Error('Token not found');
    }

    this.tokens.splice(index, 1);

    if (this.saveTokens()) {
      return true;
    } else {
      throw new Error('Failed to save tokens');
    }
  }

  /**
   * 启用 token
   */
  enableToken(id) {
    return this.editToken(id, undefined, undefined, undefined, true);
  }

  /**
   * 禁用 token
   */
  disableToken(id) {
    return this.editToken(id, undefined, undefined, undefined, false);
  }

  /**
   * 根据 URL 获取启用的 token
   */
  getEnabledTokenByUrl(url) {
    return this.tokens.find(token => token.url === url && token.enabled);
  }
}

// 导出 Token 和 TokenManager 类
module.exports = {
  Token,
  TokenManager
};
