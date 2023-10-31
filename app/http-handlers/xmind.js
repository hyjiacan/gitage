const fs = require('fs')
const JSZip = require('jszip')

const ext = /\.xmind$/i

async function handler(filename, { output }) {
  const data = fs.readFileSync(filename)
  const zip = await JSZip.loadAsync(data)

  const value = await zip.file('Thumbnails/thumbnail.png').async('nodebuffer')

  fs.writeFileSync(output, value)

  return { ext: '.png', mime: 'image/png' }
}

module.exports = {
  test: ext,
  handler: handler
}
