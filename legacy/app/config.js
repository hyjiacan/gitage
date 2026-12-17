const fs = require('fs')
const path = require('path')

const root = process.env.NODE_ENV === 'production' ? __dirname : path.resolve(path.join(__dirname, '..'))

const OPTIONS = {
  HOST: '0.0.0.0',
  PORT: 1997, 
  PROJECT_ROOT_PATH: 'projects',
  PROJECT_ROOT_URL: 'projects',
  PROJECT_CHECKOUT_PATH: "repos",
  LOG_PATH: 'logs',
  LOG_LEVEL: 'debug',
  DEBUG: process.env.NODE_ENV !== 'production',
  GIT_USERNAME: 'teamcity',
  GIT_PASSWORD: '123asd',
  // 是否要从仓库加载文件的元信息
  // 启用后，会导致文件多的页面加载速度变慢，甚至可能出现卡顿
  ENABLE_FILE_INFO: false,
  KK_FILE_VIEW: 'http://172.16.51.186:8012'
}

function readConfigFile() {
  const f = path.join(root, 'config')
  if (!fs.existsSync(f)) {
    return
  }

  const content = fs.readFileSync(f, {encoding: 'utf-8', flag: 'r'}).toString()
  content.split('\n').forEach(line => {
    if (line.trim()[0] === '#') {
      return
    }
    const match = /^\s*(?<name>[^=]+)\s*=\s*(?<value>[\S]+)/.exec(line)
    if (!match) {
      return
    }
    const name = match.groups.name.trim()
    let value = match.groups.value.trim()

    if (!name || !value) {
      return
    }

    if (typeof OPTIONS[name] === 'number') {
      value = parseInt(value)
    } else if (typeof OPTIONS[name] === 'boolean') {
      value = value === 'true'
    }
    OPTIONS[name] = value
  })
}

// 读取配置文件
readConfigFile()

if (!fs.existsSync(root)) {
  fs.mkdirSync(root, {recursive: true, mode: '777'})
}

function getGitAuthString() {
  if (!OPTIONS.GIT_USERNAME) {
    return ''
  }
  const user = encodeURIComponent(OPTIONS.GIT_USERNAME)
  if (!OPTIONS.GIT_PASSWORD) {
    return `${user}@`
  }
  const pswd = encodeURIComponent(OPTIONS.GIT_PASSWORD)
  return `${user}:${pswd}@`
}

const options = {
  name: 'Gitage',
  description: 'GitPages',
  configFile: 'gitage.config.json',
  kkFileView: OPTIONS.KK_FILE_VIEW,
  pushFile: 'gitage.push.json',
  cachePath: path.join(root, '.cache'),
  root: root,
  webRoot: path.join(root, 'web'),
  repoRoot: path.isAbsolute(OPTIONS.PROJECT_CHECKOUT_PATH) ? path.resolve(OPTIONS.PROJECT_CHECKOUT_PATH) : path.resolve(path.join(root, OPTIONS.PROJECT_CHECKOUT_PATH)),
  projectRoot: path.isAbsolute(OPTIONS.PROJECT_ROOT_PATH) ? path.resolve(OPTIONS.PROJECT_ROOT_PATH) : path.resolve(path.join(root, OPTIONS.PROJECT_ROOT_PATH)),
  projectUrl: OPTIONS.PROJECT_ROOT_URL,
  logPath: path.isAbsolute(OPTIONS.LOG_PATH) ? path.resolve(OPTIONS.LOG_PATH) : path.resolve(path.join(root, OPTIONS.LOG_PATH)),
  logLevel: OPTIONS.LOG_LEVEL,
  host: OPTIONS.HOST,
  port: OPTIONS.PORT,
  debug: OPTIONS.DEBUG,
  git: {
    username: (OPTIONS.GIT_USERNAME || '').trim(),
    password: (OPTIONS.GIT_PASSWORD || '').trim(),
    authString: getGitAuthString()
  },
  enableFileInfo: OPTIONS.ENABLE_FILE_INFO
}

function createIfNotExists(thePath) {
  if (!fs.existsSync(thePath)) {
    fs.mkdirSync(thePath, {recursive: true})
  }
}

// 创建目录
createIfNotExists(options.repoRoot)
createIfNotExists(options.projectRoot)
createIfNotExists(options.logPath)
createIfNotExists(options.cachePath)

module.exports = options
