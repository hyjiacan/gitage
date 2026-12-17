const {TokenManager} = require('../manage/tokens.js')

// 创建全局 TokenManager 实例
const tokenManager = new TokenManager()

module.exports = {
  async index(req, res) {
    await res.render('manage/index.html')
  },

  async tokens(req, res) {
    try {
      const tokens = tokenManager.getAllTokens()
      await res.render('manage/tokens.html', {
        tokens
      })
    } catch (error) {
      console.error('Failed to load tokens:', error)
      await res.render('manage/tokens.html', {
        tokens: [],
        error: 'Failed to load tokens'
      })
    }
  },

  async addToken(req, res) {
    try {
      const {url, username, token} = req.body
      const newToken = tokenManager.addToken(url, username, token)
      res.write({success: true, token: newToken}, 'application/json')
    } catch (error) {
      res.badRequest(JSON.stringify({success: false, error: error.message}))
    }
  },

  async editToken(req, res) {
    try {
      const {id} = req.params
      const {url, username, token, enabled} = req.body
      const updatedToken = tokenManager.editToken(id, url, username, token, enabled)
      res.write({success: true, token: updatedToken}, 'application/json')
    } catch (error) {
      res.badRequest(JSON.stringify({success: false, error: error.message}))
    }
  },

  async deleteToken(req, res) {
    try {
      const {id} = req.params
      tokenManager.deleteToken(id)
      res.write({success: true}, 'application/json')
    } catch (error) {
      res.badRequest(JSON.stringify({success: false, error: error.message}))
    }
  },

  async toggleToken(req, res) {
    try {
      const {id} = req.params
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
      res.write({success: true, token: updatedToken}, 'application/json')
    } catch (error) {
      res.badRequest(JSON.stringify({success: false, error: error.message}))
    }
  }
}
