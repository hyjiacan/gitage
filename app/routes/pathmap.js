const index = require('./index')
const user = require('./user')
const project = require('./project')
const staticRender = require('./static')
const hook = require('./hook')
const misc = require('./misc')
const manage = require('./manage')
const proxy = require('./proxy')
const api = require('./api')

module.exports = {
  map(router) {
    // 首页
    router.get('/', index.render)
    router.post('/proxy', proxy.handle)
    // 关于页面
    router.get('/misc/about/', misc.about)
    // 管理页面
    router.get('/manage/', manage.index)
    router.get('/manage/tokens/', manage.tokens)
    // API 路由
    router.get('/api/tokens/', api)
    router.post('/api/tokens/', api)
    router.put('/api/tokens/:id', api)
    router.del('/api/tokens/:id', api)
    router.post('/api/tokens/:id/toggle', api)
    // 静态资源
    router.get('/static/', staticRender.render)
    // GIT HOOKS
    router.request('/hook/', hook.handle)
    // 项目列表页
    router.get('/projects/', index.projects)
    // 用户项目列表项
    router.get('/projects/:user', user.index)
    // /**
    //  * 项目首页
    //  * @param {{params: {project: string}}} req
    //  */
    // router.get('/projects/:user/:project', async (req, res) => {
    //   const p = req.path.substring(`/projects/${req.params.user}/${req.params.project}`.length)
    //   await project.index(req, res, decodeURIComponent(p))
    // })
    /**
    * 项目首页
    * @param {{params: {project: string}}} req
    */
   router.get('/projects/:user/:project/:branch', async (req, res) => {
     const p = req.path.substring(`/projects/${req.params.user}/${req.params.project}/${req.params.branch}`.length)
     await project.index(req, res, p)
   })
    // 项目原始文件
    router.get('/raw/:user/:project/:branch', async (req, res) => {
      const p = req.path.substring(`/raw/${req.params.user}/${req.params.project}/${req.params.branch}`.length)
      await project.raw(req, res, p)
    })
  }
}
