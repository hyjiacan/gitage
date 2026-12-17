const fs = require('fs');
const path = require('path');

/**
 * 通用存储类
 * 提供基于存储名称的文件存储管理
 */
class Storage {
  /**
   * 构造函数
   * @param {string} basePath - 存储基础路径，默认为 './storage'
   */
  constructor(basePath = './storage') {
    this.basePath = path.resolve(basePath);
    this._ensureStorageDirectory();
    // 缓存已知的存储名称映射，避免频繁读取文件
    this._nameCache = new Map();
  }

  /**
   * 确保存储目录存在
   * @private
   */
  _ensureStorageDirectory() {
    try {
      if (!fs.existsSync(this.basePath)) {
        fs.mkdirSync(this.basePath, {recursive: true});
      }
    } catch (error) {
      console.error(`Failed to create storage directory ${this.basePath}:`, error);
      throw new Error(`Cannot create storage directory: ${error.message}`);
    }
  }

  /**
   * 规范化存储名称
   * @param {string} storeName - 存储名称
   * @returns {string} 规范化后的存储名称
   * @private
   */
  _normalizeStoreName(storeName) {
    if (!storeName || typeof storeName !== 'string') {
      throw new Error('Store name must be a non-empty string');
    }

    // 转换为小写
    let normalized = storeName.toLowerCase();

    // 替换不允许的字符为下划线
    normalized = normalized.replace(/[^a-z0-9-_]/g, '_');

    // 替换多个连续下划线为单个下划线
    normalized = normalized.replace(/_+/g, '_');

    // 移除开头和结尾的下划线
    normalized = normalized.replace(/^_+|_+$/g, '');

    // 确保不为空
    if (!normalized) {
      throw new Error('Invalid store name: normalized name is empty');
    }

    return normalized;
  }

  /**
   * 获取存储的数据文件路径
   * @param {string} normalizedStoreName - 规范化后的存储名称
   * @returns {string} 数据文件路径
   * @private
   */
  _getStoreDataFilePath(normalizedStoreName) {
    return path.join(this.basePath, `${normalizedStoreName}.json`);
  }

  /**
   * 检查存储名称冲突
   * @param {string} storeName - 原始存储名称
   * @param {string} normalizedStoreName - 规范化后的存储名称
   * @private
   */
  _checkStoreNameConflict(storeName, normalizedStoreName) {
    const dataFilePath = this._getStoreDataFilePath(normalizedStoreName);

    // 如果数据文件不存在，没有冲突
    if (!fs.existsSync(dataFilePath)) {
      return;
    }

    // 如果数据文件存在，检查其中存储的原始名称
    try {
      const fileContent = fs.readFileSync(dataFilePath, 'utf8');
      const storedData = JSON.parse(fileContent);

      // 检查是否包含原始名称信息
      if (storedData && storedData.__storage_meta && storedData.__storage_meta.originalName) {
        const recordedName = storedData.__storage_meta.originalName;
        if (recordedName !== storeName) {
          throw new Error(`Store name conflict: '${storeName}' normalizes to '${normalizedStoreName}' which is already used by '${recordedName}'`);
        }
      }
      // 如果没有元数据，可能是旧格式的数据文件，我们允许覆盖
    } catch (error) {
      if (error instanceof SyntaxError) {
        // JSON 解析失败，文件可能损坏，允许覆盖
        console.warn(`Warning: Storage file ${dataFilePath} is corrupted, will be overwritten`);
      } else {
        // 其他错误重新抛出
        throw error;
      }
    }
  }

  /**
   * 根据存储名称获取数据文件路径
   * @param {string} storeName - 存储名称
   * @returns {string} 完整数据文件路径
   * @private
   */
  _getStoreFilePath(storeName) {
    const normalizedStoreName = this._normalizeStoreName(storeName);
    this._checkStoreNameConflict(storeName, normalizedStoreName);
    return this._getStoreDataFilePath(normalizedStoreName);
  }

  /**
   * 保存数据到指定存储
   * @param {string} storeName - 存储名称
   * @param {any} data - 要保存的数据
   * @returns {boolean} 保存是否成功
   */
  save(storeName, data) {
    try {
      const filePath = this._getStoreFilePath(storeName);

      // 创建包装数据，包含元数据和用户数据
      const wrappedData = {
        __storage_meta: {
          originalName: storeName,
          normalizedName: this._normalizeStoreName(storeName),
          createdAt: new Date().toISOString(),
          version: 1
        },
        data: data  // 将用户数据存储在 data 属性中
      };

      const jsonData = JSON.stringify(wrappedData, null, 2);
      fs.writeFileSync(filePath, jsonData, 'utf8');

      // 更新缓存
      this._nameCache.set(this._normalizeStoreName(storeName), storeName);

      return true;
    } catch (error) {
      console.error(`Failed to save data to store '${storeName}':`, error);
      return false;
    }
  }

  /**
   * 从指定存储加载数据
   * @param {string} storeName - 存储名称
   * @param {any} defaultValue - 默认值（当存储不存在时返回）
   * @returns {any} 存储的数据或默认值
   */
  load(storeName, defaultValue = null) {
    try {
      const filePath = this._getStoreFilePath(storeName);

      if (!fs.existsSync(filePath)) {
        return defaultValue;
      }

      const fileContent = fs.readFileSync(filePath, 'utf8');
      const wrappedData = JSON.parse(fileContent);

      // 如果包含元数据，返回 data 属性中的用户数据；否则返回默认值
      if (wrappedData && wrappedData.__storage_meta && wrappedData.hasOwnProperty('data')) {
        return wrappedData.data;
      }

      // 对于旧格式的数据，返回默认值
      return defaultValue;
    } catch (error) {
      console.error(`Failed to load data from store '${storeName}':`, error);
      return defaultValue;
    }
  }

  /**
   * 删除指定存储
   * @param {string} storeName - 存储名称
   * @returns {boolean} 删除是否成功
   */
  delete(storeName) {
    try {
      const normalizedStoreName = this._normalizeStoreName(storeName);
      const dataFilePath = this._getStoreDataFilePath(normalizedStoreName);

      // 删除数据文件
      if (fs.existsSync(dataFilePath)) {
        fs.unlinkSync(dataFilePath);
      }

      // 从缓存中移除
      this._nameCache.delete(normalizedStoreName);

      return true;
    } catch (error) {
      console.error(`Failed to delete store '${storeName}':`, error);
      return false;
    }
  }

  /**
   * 检查存储是否存在
   * @param {string} storeName - 存储名称
   * @returns {boolean} 存储是否存在
   */
  exists(storeName) {
    try {
      const filePath = this._getStoreFilePath(storeName);
      return fs.existsSync(filePath);
    } catch (error) {
      console.error(`Failed to check existence of store '${storeName}':`, error);
      return false;
    }
  }

  /**
   * 列出所有可用存储
   * @returns {string[]} 存储名称列表
   */
  listStores() {
    try {
      if (!fs.existsSync(this.basePath)) {
        return [];
      }

      const files = fs.readdirSync(this.basePath);
      const storeNames = [];

      // 查找所有 .json 文件并读取原始名称
      files.forEach(file => {
        if (file.endsWith('.json')) {
          try {
            const filePath = path.join(this.basePath, file);
            const fileContent = fs.readFileSync(filePath, 'utf8');
            const storedData = JSON.parse(fileContent);

            // 从元数据中获取原始名称
            if (storedData && storedData.__storage_meta && storedData.__storage_meta.originalName) {
              const originalName = storedData.__storage_meta.originalName;
              if (!storeNames.includes(originalName)) {
                storeNames.push(originalName);
              }
            }
          } catch (error) {
            // 忽略无法解析的文件
            console.warn(`Failed to read storage file ${file}:`, error.message);
          }
        }
      });

      return storeNames;
    } catch (error) {
      console.error('Failed to list stores:', error);
      return [];
    }
  }
}

module.exports = Storage;
