const fs = require("fs");
const path = require("path");
const crypto = require("crypto");
const child_process = require("child_process");
const util = require("util");
const iconv = require("iconv-lite");
const logger = require("./logger");
const charsets = require("./charsets");

module.exports = {
  /**
   *
   * @param fileName
   * @param decodeAsJson
   * @return {Promise<String>}
   */
  async readFileContent(fileName, decodeAsJson) {
    const buffer = await util.promisify(fs.readFile)(fileName, {
      flag: "r",
    });

    // 当未检测到编码时，使用 gb2312
    const charset = charsets.detect(buffer, "gb2312");
    const content = iconv.decode(buffer, charset);
    if (decodeAsJson) {
      return JSON.parse(content);
    }
    return content;
  },

  /**
   *
   * @param fileName
   * @return {Promise<Buffer>}
   */
  async readFile(fileName) {
    return util.promisify(fs.readFile)(fileName, {
      flag: "r",
    });
  },

  /**
   * 读取目录
   * @param targetPath
   * @param isFile
   * @return {Promise<[]>}
   */
  async readDir(targetPath, isFile = false) {
    const dirs = await this.readEntities(targetPath);
    return dirs.filter((dirName) => {
      // 隐藏目录，不需要
      if (dirName.startsWith(".")) {
        return false;
      }
      const dirPath = path.join(targetPath, dirName);
      const stat = fs.statSync(dirPath);
      return isFile ? stat.isFile() : stat.isDirectory();
    });
  },

  /**
   * 读取目录
   * @param targetPath
   * @return {Promise<[]>}
   */
  async readEntities(targetPath) {
    const dirs = await util.promisify(fs.readdir)(targetPath);
    return dirs.filter((dirName) => {
      // 隐藏目录，不需要
      if (dirName.startsWith(".")) {
        return false
      }
      // markdown 的资源目录，不需要
      if (dirName.endsWith(".assets")) {
        return false
      }

      return true
    });
  },

  /**
   *
   * @param filename
   * @param content
   * @return {Promise<unknown>}
   */
  async writeFile(filename, content) {
    const dir = path.dirname(filename);
    if (!fs.existsSync(dir)) {
      fs.mkdirSync(dir, { recursive: true, mode: "777" });
    }
    if (typeof content === "object") {
      content = JSON.stringify(content, null, 2);
    }
    return util.promisify(fs.writeFile)(filename, content, {
      encoding: "utf-8",
    });
  },

  /**
   *
   * @param res
   * @param pathName
   * @return {boolean}
   */
  checkPath(res, pathName) {
    if (fs.existsSync(pathName)) {
      return true;
    }
    logger.info(`Path not found: ${pathName}`);
    res.notFound();
    return false;
  },
  /**
   *
   * @param cmd
   * @param workingDir
   * @return {Promise<{stdout: *, stderr: *}>}
   */
  async runCommandSync(cmd, workingDir) {
    logger.info(`[exec] Start: ${cmd}\n #>WorkingDIR= ${workingDir}`);
    const { stdout, stderr } = child_process.execSync(cmd, {
      windowsHide: true,
      cwd: workingDir,
    });
    const output = {
      stdout,
      stderr,
    };
    if (stdout) {
      logger.debug("[exec] Result of STDOUT: \n" + this.iconv(stdout));
    }
    if (stderr) {
      logger.info("[exec] Result of STDERR: \n" + this.iconv(stderr));
    }
    logger.info(`[exec] End: ${cmd}`);
    return output;
  },
  /**
   * 
   * @param cmd
   * @param workingDir
   * @return {Promise<{stdout: *, stderr: *}>}
   */
  async runCommand(cmd, workingDir) {
    logger.info(`[exec] Start: ${cmd}\n #>WorkingDIR= ${workingDir}`);
    const { stdout, stderr } = await util.promisify(child_process.exec)(cmd, {
      windowsHide: true,
      cwd: workingDir,
    });
    const output = {
      stdout,
      stderr,
    };
    if (stdout) {
      logger.debug("[exec] Result of STDOUT: \n" + this.iconv(stdout));
    }
    if (stderr) {
      logger.info("[exec] Result of STDERR: \n" + this.iconv(stderr));
    }
    logger.info(`[exec] End: ${cmd}`);
    return output;
  },
  /**
   *
   * @param req
   * @return {Promise<Buffer>}
   */
  async receivePostData(req) {
    return new Promise((resolve, reject) => {
      let buffer = [];
      req.on("data", (chunk) => {
        buffer.push(chunk);
      });

      req.on("end", () => {
        resolve(Buffer.concat(buffer));
      });
      req.on("error", (e) => {
        reject(e);
      });
    });
  },
  /**
   *
   * @param filename
   * @return {Promise<string>}
   */
  async getFileMd5(filename) {
    return new Promise((resolve) => {
      const md5sum = crypto.createHash("md5");
      const stream = fs.createReadStream(filename);
      stream.on("data", (chunk) => {
        md5sum.update(chunk);
      });
      stream.on("end", () => {
        const md5 = md5sum.digest("hex");
        resolve(md5);
      });
    });
  },
  /**
   *
   * @param {Number} delay 单位为毫秒
   * @return {Promise<unknown>}
   */
  async sleep(delay) {
    return new Promise((resolve) => {
      setTimeout(() => {
        resolve();
      }, delay);
    });
  },
  iconv(buffer) {
    if (typeof buffer === "string") {
      buffer = new Buffer(buffer);
    }
    const charset = charsets.detect(buffer, "gb2312");
    return iconv.decode(buffer, charset);
  },
};
