const fs = require('fs')
const path = require('path')

const logger = require('./logger')
const util = require('./util')
const cache = require('./cache')
const config = require('../config')
const os = require('os')
// const options = require('../config')

const VERBOSE = '' // --verbose

const FLAG_DIR = path.join(config.projectRoot, '#pending#')

async function setFlag(name) {
  await util.writeFile(path.join(FLAG_DIR, name.replace(/[\\/]/g, '#')), '')
}

function removeFlag(name) {
  fs.unlinkSync(path.join(FLAG_DIR, name.replace(/[\\/]/g, '#')))
}

/**
 * 从 GIT 检出代码
 * @param {{repository: {full_name: string, clone_url: string}}} data
 * @return {Promise<string>}
 */
async function checkoutRepo(data) {
  /**
   * @type {{owner: object, ref_type: string}} repository
   * @type {string} ref 操作名称（branch名称/tag名称）
   */
  const { repository, ref } = data
  const name = repository.name
  const branch = ref.split('/')[2]

  // 由用户名和项目名称组成
  const tempDir = path.join(config.repoRoot, repository.owner.username, name, branch)

  const fullName = [repository.owner.username, name, branch].join('/')

  logger.info(`Checking out repository: ${fullName}`)

  const repoUrl = new URL(repository.clone_url)
  if (config.git.username) {
    repoUrl.username = config.git.username
  }
  if (config.git.password) {
    repoUrl.password = config.git.password
  }

  // 判断请求是否有效
  // 加载 gitage.config.json
  // 当文件不存在时返回 500
  const url = repoUrl.href

  // 写检出标记
  await setFlag(fullName)
  try {
    logger.info(`Checkout: ${url}`)

    let dirExists = fs.existsSync(tempDir)

    // .git 目录是否存在
    if (dirExists && !fs.existsSync(path.join(tempDir, '.git'))) {
      fs.rmSync(tempDir, { recursive: true })
      dirExists = false
    }

    if (dirExists) {
      // 仓库的地址可能发生变化，在 checkout 前，先重新设置一下 clone 地址
      // git remote set-url origin [url]
      await util.runCommand(`git remote set-url origin ${url}`, tempDir)
      // 清空工作目录
      await util.runCommand(`git clean -f -d "${tempDir}"`, tempDir)
      // logger.info(`rm: ${dist}`)
      // fs.rmSync(dist, {recursive: true})
      // git --work-tree=${WEB_DIR} checkout --force
      await util.runCommand(`git fetch origin ${branch} --prune ${VERBOSE}`, tempDir)
      await util.runCommand(`git reset --hard origin/${branch}`, tempDir)
      const head = await util.readFileContent(path.join(tempDir, '.git', 'HEAD'))
      logger.info('Checking current branch name: ' + head)
      if (!head.startsWith(`ref: refs/heads/${branch}`)) {
        await util.runCommand(`git checkout -B ${branch} -f`, tempDir)
      }
      await util.runCommand(`git reset --hard origin/${branch}`, tempDir)
      try {
        await util.runCommand(`git merge --abort`, tempDir)
      } catch (e) {
        // ignore
      }
      await util.runCommand(`git pull origin ${branch} ${VERBOSE}`, tempDir)
    } else {
      logger.info(`mkdir: ${tempDir}`)
      fs.mkdirSync(tempDir, { recursive: true, mode: '777' })

      // 克隆代码
      // await util.runComman(`git clone -b ${branch} ${VERBOSE} --depth=1 ${url} "${tempDir}"`, tempDir)
      await util.runCommand(`git clone -b ${branch} ${VERBOSE} ${url} "${tempDir}"`, tempDir)
    }
    logger.info('Repository is ready to go')

    // 写 push 数据
    await util.writeFile(path.join(tempDir, config.pushFile), data)

    const configFile = path.join(tempDir, config.configFile)

    let pageConfig
    if (fs.existsSync(configFile)) {
      pageConfig = await util.readFileContent(configFile, true)
      //   if (pageConfig.tag) {
      //     if (type !== 'tag' || eventType !== 'create') {
      //       return 'Ignore: not a tag'
      //     }
      //   }
      //   if (pageConfig.branch) {
      //     if (branch !== pageConfig.branch) {
      //       return `Ignore: branch ${branch} is not expected`
      //     }
      //   }
    } else {
      // 文件不存在？ 不存在这种情形
    }

    // 移动目录
    const workingDir = path.join(config.projectRoot, repository.owner.username, name, branch)
    if (fs.existsSync(workingDir)) {
      fs.rmSync(workingDir, { recursive: true })
    }
    try {
      fs.mkdirSync(workingDir, { recursive: true })
    } catch (e) {
      logger.warn(`mkdir failed: ${e.message}, Will retry in 500ms`)
      await util.sleep(500)
      fs.mkdirSync(workingDir, { recursive: true })
    }

    const ignore = pageConfig && pageConfig.ignore ? pageConfig.ignore : []
    ignore.push('.git')

    const ignoreFile = path.join(config.repoRoot, '.ignore', `${repository.owner.username}/${name}.txt`)
    if (!fs.existsSync(path.dirname(ignoreFile))) {
      fs.mkdirSync(path.dirname(ignoreFile), { recursive: true })
    }

    // // renameSync 无法跨分区工作，所以弃之不用
    // fs.renameSync(dist, workingDir)
    if (process.platform === 'win32') {
      // Windows
      // 忽略使用绝对路径
      // 忽略的文件/目录
      // gitage.config.js ->
      // ignore: []
      fs.writeFileSync(ignoreFile, ignore.map(item => path.join(tempDir, item)).join(os.EOL), { encoding: 'utf8' })

      await util.runCommand(`xcopy "${tempDir}" "${workingDir}" /S /I${VERBOSE ? '' : ' /Q'} /EXCLUDE:${ignoreFile}`, tempDir)
    } else {
      // Linux
      // 忽略使用相对路径
      // 忽略的文件/目录
      // gitage.config.js ->
      // ignore: []
      fs.appendFileSync(ignoreFile, ignore.join(os.EOL), { encoding: 'utf8' })
      const command = [
        'rsync',
        '-ar',
        '--exclude-from',
        ignoreFile,
        // 需要添加 / 作为路径结束符，否则复制目录会重复，如:
        // temp: /a/b/c
        // work: /aa/bb/c
        // 输出: /aa/bb/c/c
        tempDir + '/',
        workingDir
      ]
      await util.runCommand(command.join(' '), tempDir)
    }

    // 移除此仓库相关的缓存
    cache.remove('index', 'meta')
    cache.remove('catalog', fullName)
    cache.remove('handlers', fullName)
    cache.remove('projects', 'projects')
    cache.remove('file-vcs-info', fullName)
    logger.info('Checkout done!')
  } catch (e) {
    logger.error(e)
  } finally {
    // 移除检出标记
    removeFlag(fullName)
  }
}

module.exports = {
  checkout: checkoutRepo,
  /**
   * 清空检出标记
   */
  clearFlag() {
    if (fs.existsSync(FLAG_DIR)) {
      fs.rmSync(FLAG_DIR, { recursive: true })
    }
  },
  /**
   * 项目是否正在部署
   * @param fullName
   * @return {boolean}
   */
  isPending(fullName) {
    return fs.existsSync(path.join(FLAG_DIR, fullName.replace(/[\\/]/g, '#')))
  },
  /**
   * 获取仓库内某个文件的最后更新时间和用户
   * @param fullName
   * @param filePath
   * @return {Promise<void>}
   */
  async getFileInfo(fullName, filePath) {
    if (!config.enableFileInfo) {
      return {}
    }

    const cacheName = `${fullName}/${filePath}.json`

    const cacheData = await cache.get('file-vcs-info', cacheName)
    if (cacheData) {
      return cacheData
    }

    const tempDir = path.join(config.repoRoot, fullName)
    try {
      const { stdout } = await util.runCommand(`git log -1 --format=fuller -- "${filePath}"`, tempDir)

      // commit 8e7b9877f68ccd08c770f891a28d887e2810c627
      // Merge: e07453c fd210c2 这行在有合并时会出现
      // Author:     hyjiacan <hyjiacan@163.com>
      // AuthorDate: Tue Jul 28 10:37:11 2020 +0800
      // Commit:     hyjiacan <hyjiacan@163.com>
      // CommitDate: Tue Jul 28 10:37:11 2020 +0800
      //
      //     Modified   docs/AJAX.md
      if (!stdout) {
        return null
      }
      const lines = stdout.split('\n')
      const hasMerge = lines[1].startsWith('Merge:')
      let authorLine
      let authorDate
      if (hasMerge) {
        authorLine = lines[2]
        authorDate = lines[3]
      } else {
        authorLine = lines[1]
        authorDate = lines[2]
      }
      const { user } = /^Author:\s*(?<user>[\S]+)/.exec(authorLine).groups
      const { date, timezone } = /^AuthorDate:\s*(?<date>.+)(?<timezone>\+\d{4})$/.exec(authorDate).groups
      // 从第6/7行开始为消息内容
      // 移除首尾的空白字符
      const message = lines.slice(hasMerge ? 7 : 6).join('\n').trim()

      const localDate = new Date(date)
      // 得到的单位为分钟
      const offset = parseInt(timezone.substr(0, 1) + '1') *
        (parseInt(timezone.substr(1, 2)) * 60 + parseInt(timezone.substr(3, 2)))
      localDate.setMinutes(localDate.getMinutes() + offset)

      const info = {
        user,
        date: localDate.toJSON()
          .replace('T', ' ')
          .replace('Z', ''),
        message
      }

      cache.set('file-vcs-info', cacheName, info)

      return info
    } catch (e) {
      logger.error(e)
      return {}
    }
  },
  async getRepoUrl(fullName) {
    const tempDir = path.join(config.repoRoot, fullName)
    return util.runCommand(`git remote get-url origin`, tempDir).then(res => res.stdout).catch(() => {
      return util.runCommand(`git remote -v`, tempDir).then(res => {
        // origin\thttp://172.16.51.90:3000/hyjiacan/wa-ui-static (fetch)
        const fetchLine = res.stdout.split('\n').filter(line => line.endsWith('(fetch)'))[0]
        return fetchLine.split(/\s+/)[1]
      })
    })
  }
}
