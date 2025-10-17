const fs = require("fs");
const path = require("path");
// const {Worker} = require('worker_threads')

const config = require("../config");

const MIME = require("../assets/mime");
const util = require("../misc/util");
const logger = require("../misc/logger");
const deploy = require("../misc/deploy");
const cache = require("../misc/cache");
const handlers = require("../http/handlers");

// const catalogWorkerFile = path.resolve(path.join(config.root, 'workers/catalog.js'))

// const catalogWorker = new Worker(catalogWorkerFile)

const PAGE_CONFIG_MAP = Object.create(null);

// catalogWorker.setMaxListeners(Infinity)

// 读取配置文件
async function getPageConfig(userName, projectName, branchName) {
  const id = `${userName}/${projectName}/${branchName}`;

  let conf = PAGE_CONFIG_MAP[id];
  if (conf) {
    return conf;
  }

  const projectPath = path.join(
    config.projectRoot,
    userName,
    projectName,
    branchName
  );
  const configFile = path.join(projectPath, config.configFile);
  const pageConfig = fs.existsSync(configFile)
    ? await util.readFileContent(configFile, true)
    : Object.create(null);
  const dirName = pageConfig.path || "docs";
  const pageRoot = (PAGE_CONFIG_MAP[id] = path.join(projectPath, dirName));
  // 部署内容的类型
  const contentType = pageConfig.type;

  let indexFile;
  if (pageConfig.index) {
    indexFile = path.join(pageRoot, pageConfig.index);
  } else if (contentType === "markdown") {
    indexFile = path.join(pageRoot, "index.md");
    if (!fs.existsSync(indexFile)) {
      indexFile = path.join(pageRoot, "readme.md");
    }
  } else {
    indexFile = path.join(pageRoot, "index.html");
  }

  conf = {
    index: indexFile,
    root: pageRoot,
    type: contentType,
    dirName,
  };

  PAGE_CONFIG_MAP[id] = conf;

  return conf;
}

/**
 * 读取项目下的 readme 文件，并返回其文件名
 * @param projectPath
 * @return {Promise<string|null>}
 */
async function getReadmeFile(projectPath) {
  const files = await util.readDir(projectPath, true);
  // 查找第一个 以 readme 开头的文件即可
  // 忽略大小写
  for (const file of files) {
    if (/^readme/i.test(file)) {
      return path.join(file);
    }
  }
  return null;
}

// async function getMarkdownCatalog(currentPath) {
//   return new Promise((resolve, reject) => {
//     try {
//       catalogWorker.on('error', e => {
//         reject(e)
//       })
//       catalogWorker.on('message', catalog => {
//         resolve(catalog)
//       })
//       catalogWorker.postMessage({
//         path: currentPath, context: {
//           config,
//           deploy,
//           util,
//           MIME,
//           handlers
//         }
//       })
//     } catch (e) {
//       reject(e)
//     }
//   })
// }

function getMeta(filename) {
  const relPath = path.relative(config.projectRoot, filename);
  const match = /^(?<project>.+?[/\\].+?[/\\].+?)[/\\](?<file>.+)$/.exec(
    relPath
  );
  const { project, file } = match.groups;
  return deploy.getFileInfo(project, file);
}

/**
 * 根据 markdown 文件结构生成目录
 * @return {Promise<>}
 */
async function getMarkdownCatalog(currentPath, root) {
  root = root || currentPath;
  const relativeRoot = path.relative(root, currentPath);
  const entities = await util.readEntities(currentPath);

  // entities.sort((a, b) => a > b ? 1 : -1)

  const dirs = [];
  const files = [];

  for (const entity of entities) {
    const abs = path.join(currentPath, entity);
    const stat = fs.statSync(abs);
    const meta = await getMeta(abs);
    // 读取目录
    if (stat.isDirectory()) {
      const children = await getMarkdownCatalog(abs, root);
      if (!children.length) {
        continue;
      }
      dirs.push({
        type: "dir",
        name: path.basename(entity),
        children,
        meta
      });
    }
    if ([config.configFile, config.pushFile].includes(entity)) {
      continue
    }
    // 文件
    const ext = path.extname(entity);
    const mime = MIME[ext] || "application/octet-stream";
    if (
      !/^\.(md|markdown|txt|text)$/i.test(ext) &&
      !handlers.match(ext, mime, stat.size)
    ) {
      continue;
    }
    files.push({
      name: path.basename(entity),
      ext,
      file: encodeURI(path.join(relativeRoot, entity).replace(/\\/g, "/")),
      meta,
    });
  }
  return dirs.concat(files);
}

async function renderMarkdown(res, option) {
  let {
    userName,
    projectName,
    branchName,
    requestName,
    docRoot,
    catalog,
    isReadme,
  } = option;

  // 这是原始的 push 数据
  const project = await util.readFileContent(
    path.join(
      config.projectRoot,
      userName,
      projectName,
      branchName,
      config.pushFile
    ),
    true
  );
  requestName = requestName.replace(/\\/g, "/");

  await res.render("file.html", {
    $project: project,
    kkfileview: config.kkFileView,
    userName,
    projectName,
    branchName,
    catalog: catalog || [],
    file: encodeURI(requestName.replace(/^\//, "")),
    name: path.basename(requestName),
    ext: path.extname(requestName),
    isReadme,
    editUrl: [
      project.repository.html_url.replace(/\/$/g, ""),
      '_edit',
      project.ref.split('/').pop(),
      // project.ref.replace("refs/heads", "src/branch"),
      isReadme ? "" : docRoot.replace(/^\/(.+?)?\/?$/g, "$1"),
      requestName.replace(/^\//, ""),
    ]
      .filter((i) => !!i)
      .join("/"),
  });
}

module.exports = {
  async read(userPath) {
    const projects = [];
    const dirs = await util.readDir(userPath);

    for (const dir of dirs) {
      const projectPath = path.join(userPath, dir);
      const branches = await util.readDir(projectPath);

      for (const branch of branches) {
        // 这是原始的 push 数据
        const project = await util.readFileContent(
          path.join(projectPath, branch, config.pushFile),
          true
        );
        project.branch = branch;

        // 确保 commits 字段存在且为数组
        if (!project.hasOwnProperty('commits') || !Array.isArray(project.commits)) {
          project.commits = [];
        }

        // 追加 readme 文件信息
        const readmeFile = await getReadmeFile(path.join(projectPath, branch));
        if (readmeFile) {
          project.readme = readmeFile;
        }
        projects.push(project);
      }
    }

    return projects;
  },
  async index(req, res, requestPath) {
    const userName = req.params.user;
    const projectName = req.params.project;
    const branchName = req.params.branch;

    const projectPath = path.join(
      config.projectRoot,
      userName,
      projectName,
      branchName
    );

    if (!util.checkPath(res, projectPath)) {
      return;
    }

    const fullName = `${userName}/${projectName}/${branchName}`;

    if (deploy.isPending(fullName)) {
      await res.notAvailable("项目正在部署，<br/>请稍等片刻...", "text/plain");
      return;
    }

    const conf = await getPageConfig(userName, projectName, branchName);

    // 查看项目的 readme
    if (/^\/readme\.(md|markdown|txt|text)$/i.test(requestPath)) {
      if (!util.checkPath(res, path.join(projectPath, requestPath))) {
        return;
      }
      await renderMarkdown(res, {
        userName,
        projectName,
        branchName,
        requestName: requestPath,
        docRoot: conf.dirName,
        isReadme: true,
      });
      return;
    }

    const filename =
      requestPath === "/" ? conf.index : path.join(conf.root, requestPath);

    const abs = path.resolve(filename);

    // 如果最后的绝对路径不是以 projectPath 开头，表示越权访问了
    if (!abs.startsWith(projectPath)) {
      logger.warn(`Access denied: ${requestPath}`);
      res.notFound();
      await res.render("server/404.html", {
        userName,
        projectName,
        branchName,
        requestName: path.relative(conf.root, filename),
        docRoot: conf.dirName,
        requestPath,
      });
      return;
    }

    const ext = path.extname(filename);

    // 部署的是 markdown 内容
    if (
      conf.type === "markdown" &&
      (/^\.(markdown|md|txt|text)$/i.test(ext) ||
        handlers.match(ext, MIME[ext]))
    ) {
      const catalog = await cache.get("catalog", fullName, () => {
        return getMarkdownCatalog(conf.root);
      });
      await renderMarkdown(res, {
        userName,
        projectName,
        branchName,
        requestName: path.relative(conf.root, filename),
        docRoot: conf.dirName,
        catalog,
      });
      return;
    }

    // 文件是否存在
    if (!fs.existsSync(abs)) {
      // logger.warn(`Asset not found: ${abs}`)
      // res.notFound()
      let repoUrl = new URL(await deploy.getRepoUrl(fullName));
      repoUrl = `${repoUrl.origin}/${repoUrl.pathname}`;
      const url = new URL(repoUrl)
      const confDir = conf.dirName[0] === '/' ? conf.dirName.substring(1) : conf.dirName
      let x = `${userName}/${projectName}/src/branch/${branchName}/${confDir}/${requestPath}`
      x = x.replace(/\.[\\/]/g, '').replace(/[\\/]{2,}/g, '/')
      // console.log('==============================================')
      // console.log(branchName, confDir, requestPath)
      // console.log(x)
      // console.log('==============================================')
      url.pathname = x
      await res.render("explorer.html", {
        projectName,
        userName,
        branchName,
        repoUrl,
        paths: [],
        currentPath: "/",
        entities: await this.getEntitiesFromPath(
          path.dirname(abs),
          projectPath,
          fullName
        ),
        dirUrl: url.href,
      });
      return;
    }

    const content = await util.readFile(filename);
    const mime = MIME[ext] || "application/octet-stream";
    res.write(content, mime);
  },
  async getEntitiesFromPath(dirname, projectRoot, fullName) {
    const entities = await util.readEntities(dirname);
    // 先排序，直接排字符串更方便
    entities.sort((a, b) => {
      return a.toLowerCase() > b.toLowerCase() ? 1 : -1;
    });

    const dirs = [];
    const files = [];
    for (const entity of entities) {
      const fullname = path.join(dirname, entity);
      const stat = fs.statSync(fullname);
      const ext = path.extname(fullname);
      const size = stat.size;
      const vcsInfo = await deploy.getFileInfo(
        fullName,
        path.relative(projectRoot, fullname)
      );

      if (stat.isFile()) {
        if ([config.configFile, config.pushFile].indexOf(entity) !== -1) {
          // 忽略配置相关文件
          continue;
        }
        const isImage = /\.(jpg|jpeg|bmp|png|gif)$/i.test(ext);
        const isSvg = /\.svg$/i.test(ext)
        files.push({
          name: entity,
          type: "file",
          isImage,
          isSvg,
          previewable:
            !isImage && !isSvg &&
            !!handlers.match(
              ext,
              MIME[ext] || "application/octet-stream",
              size
            ),
          meta: vcsInfo,
          // mtime: stat.mtime,
          // size: size
        });
      } else {
        dirs.push({
          name: entity,
          type: "dir",
          isImage: false,
          meta: vcsInfo,
        });
      }
    }
    return [...dirs, ...files];
  },
  async raw(req, res, requestPath) {
    const userName = req.params.user;
    const projectName = req.params.project;
    const branchName = req.params.branch;

    const projectPath = path.join(
      config.projectRoot,
      userName,
      projectName,
      branchName
    );

    if (!util.checkPath(res, projectPath)) {
      return;
    }

    const fullName = `${userName}/${projectName}/${branchName}`;

    if (deploy.isPending(fullName)) {
      await res.notAvailable("项目正在部署，<br/>请稍等片刻...", "text/plain");
      return;
    }
    const conf = await getPageConfig(userName, projectName, branchName);

    const filename = /^\/readme\.(md|markdown|txt|text)/i.test(requestPath)
      ? path.join(projectPath, requestPath)
      : path.join(conf.root, requestPath);

    const abs = path.resolve(filename);

    // 如果最后的绝对路径不是以 projectPath 开头，表示越权访问了
    if (!abs.startsWith(projectPath)) {
      logger.debug(`The path requested dose not start with projectPath\nrequest: ${abs}\nproject: ${projectPath}`)
      res.notFound();
      await res.render("server/404.html", {
        userName,
        projectName,
        branchName,
        requestName: path.relative(conf.root, filename),
        docRoot: conf.dirName,
        requestPath,
      });
      return;
    }

    // 文件是否存在
    if (!fs.existsSync(abs)) {
      logger.debug(`The path requested dose not exists\nrequest: ${abs}`)
      res.notFound();
      await res.render("server/404.html", {
        userName,
        projectName,
        branchName,
        requestName: path.relative(conf.root, filename),
        docRoot: conf.dirName,
        requestPath,
      });
      return;
    }

    if (fs.statSync(abs).isDirectory()) {
      // 如果存在 index.html 就使用这个文件
      const indexFile = path.join(abs, "index.html");
      if (fs.existsSync(indexFile)) {
        res.write(
          fs.readFileSync(indexFile, {
            encoding: "utf8",
          }),
          "text/html"
        );
        return;
      }
      let repoUrl = new URL(await deploy.getRepoUrl(fullName));
      repoUrl = `${repoUrl.origin}/${repoUrl.pathname}`;
      const paths = path.relative(conf.root, abs).split(path.sep);
      // 当前项
      const currentPath = paths.pop();
      const url = new URL(repoUrl)
      const confDir = conf.dirName[0] === '/' ? conf.dirName.substring(1) : conf.dirName
      let x = `${userName}/${projectName}/src/branch/${branchName}/${confDir}/${requestPath}`
      x = x.replace(/\.[\\/]/g, '').replace(/[\\/]{2,}/g, '/')
      // console.log('==============================================')
      // console.log(branchName, confDir, requestPath)
      // console.log(x)
      // console.log('==============================================')
      url.pathname = x
      await res.render("explorer.html", {
        projectName,
        userName,
        branchName,
        repoUrl,
        paths: paths,
        currentPath,
        entities: await this.getEntitiesFromPath(abs, projectPath, fullName),
        dirUrl: url.href,
      });
      return;
    }

    let ext = path.extname(abs);
    let mime = MIME[ext] || "application/octet-stream";

    let outputFilename;
    if (req.query.download) {
      res.header("Content-Disposition", "attachment");
      outputFilename = abs;
    } else {
      // 下载时不需要去做这个事
      const result = await handlers.handle(abs, ext, mime);
      if (result) {
        ext = result.ext;
        mime = result.mime;
        outputFilename = result.file;
      } else {
        outputFilename = abs;
      }
    }
    let content;
    if (mime.startsWith("text/")) {
      content = await util.readFileContent(outputFilename);
    } else {
      content = await util.readFile(outputFilename);
    }
    res.write(content, mime);
  },
};
