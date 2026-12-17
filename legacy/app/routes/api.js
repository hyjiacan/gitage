const { TokenManager } = require('../manage/tokens.js')

// 创建全局 TokenManager 实例
const tokenManager = new TokenManager()

// Token API 路由处理器
async function getTokens(req, res) {
  try {
    const tokens = tokenManager.getAllTokens()
    res.write({ success: true, tokens }, 'application/json')
  } catch (error) {
    res.write({ success: false, error: error.message }, 'application/json')
    res.response.statusCode = 500
  }
}

async function addToken(req, res) {
  try {
    const { url, username, token } = req.body
    const newToken = tokenManager.addToken(url, username, token)
    res.write({ success: true, token: newToken }, 'application/json')
  } catch (error) {
    res.badRequest(JSON.stringify({ success: false, error: error.message }))
  }
}

async function editToken(req, res) {
  try {
    const { id } = req.params
    const { url, username, token, enabled } = req.body
    const updatedToken = tokenManager.editToken(id, url, username, token, enabled)
    res.write({ success: true, token: updatedToken }, 'application/json')
  } catch (error) {
    res.badRequest(JSON.stringify({ success: false, error: error.message }))
  }
}

async function deleteToken(req, res) {
  try {
    const { id } = req.params
    tokenManager.deleteToken(id)
    res.write({ success: true }, 'application/json')
  } catch (error) {
    res.badRequest(JSON.stringify({ success: false, error: error.message }))
  }
}

async function toggleToken(req, res) {
  try {
    const { id } = req.params
    const token = tokenManager.getTokenById(id)
    if (!token) {
      throw new Error('Token not found')
    }

    if (token.enabled) {
      tokenManager.disableToken(id)
    } else {
      tokenManager.enableToken(id)
    }

    const updatedToken = tokenManager.getTokenById(id)
    res.write({ success: true, token: updatedToken }, 'application/json')
  } catch (error) {
    res.badRequest(JSON.stringify({ success: false, error: error.message }))
  }
}

module.exports = async function apiRouter(req, res) {
  const method = req.method
  const path = req.path

  // 处理不同的API路径
  if (path === '/api/tokens/') {
    if (method === 'GET') {
      return await getTokens(req, res)
    } else if (method === 'POST') {
      return await addToken(req, res)
    }
  } else if (path.startsWith('/api/tokens/')) {
    const idMatch = path.match(/^\/api\/tokens\/([^\/]+)\/?$/)
    const toggleMatch = path.match(/^\/api\/tokens\/([^\/]+)\/toggle\/?$/)

    if (idMatch) {
      const id = idMatch[1]
      req.params = { id }

      if (method === 'PUT') {
        return await editToken(req, res)
      } else if (method === 'DELETE') {
        return await deleteToken(req, res)
      }
    } else if (toggleMatch) {
      const id = toggleMatch[1]
      req.params = { id }

      if (method === 'POST') {
        return await toggleToken(req, res)
      }
    }
  }

  // 如果没有匹配的路由
  res.notFound()
}