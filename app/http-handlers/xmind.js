const fs = require('fs')
const JSZip = require('jszip')

const ext = /\.xmind$/i

async function handler(filename, { output }) {
  const data = fs.readFileSync(filename)
  const zip = await JSZip.loadAsync(data)
  // 8.2.0 开始
  if (!zip.file('Thumbnails/thumbnail.png')) {
    fs.writeFileSync(output, '<div style="color: red;">不支持的 XMind 文件，请使用 <b>8.2.0</b>或更高版本。</div>', { encoding: 'utf8' })
    return { ext: '.html', mime: 'text/html' }
  }
  const value = await zip.file('Thumbnails/thumbnail.png').async('nodebuffer')

  fs.writeFileSync(output, value)

  return { ext: '.png', mime: 'image/png' }
}

module.exports = {
  test: ext,
  handler: handler
}
