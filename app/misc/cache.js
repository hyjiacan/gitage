const fs = require('fs')
const path = require('path')
const config = require('../config')
const util = require('../misc/util')
const logger = require('../misc/logger')

const cachePath = config.cachePath

function getCacheFileName(type, name) {
  const filename = path.join(cachePath, type, name)
  const dirName = path.dirname(filename)
  if (!fs.existsSync(dirName)) {
    fs.mkdirSync(dirName, {recursive: true})
  }
  return filename
}

module.exports = {
  /**
   *
   * @param {string} type
   * @param {string} name
   * @param {function} defaultValueGetter
   * @return {Promise<any>}
   */
  async get(type, name, defaultValueGetter) {
    const filename = getCacheFileName(type, name)
    if (fs.existsSync(filename)) {
      return util.readFileContent(filename, true)
    }
    if (!defaultValueGetter) {
      return null
    }
    const result = await defaultValueGetter()
    await this.set(type, name, result)
    return result
  },
  async set(type, name, content) {
    await util.writeFile(getCacheFileName(type, name), JSON.stringify(content))
  },
  remove(type, name) {
    const filename = getCacheFileName(type, name)
    if (fs.existsSync(filename)) {
      logger.debug(`Remove directory "${filename}"`)
      try {
        fs.rmSync(filename, {recursive: true})
      } catch (e) {
        logger.error(e)
      }
    } else {
      logger.info(`cache "${filename}" not found`)
    }
  },
  clear() {
    if (fs.existsSync(cachePath)) {
      logger.info('Clear cache directories')
      fs.rmSync(cachePath, {recursive: true})
    }
  }
}
