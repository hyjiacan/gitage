const depends = require('../depends.js')

depends.sort((a, b) => a.name > b.name ? 1 : -1)

module.exports = {
  async about(req, res) {
    await res.render('misc/about.html', {
      depends
    })
  }
}
