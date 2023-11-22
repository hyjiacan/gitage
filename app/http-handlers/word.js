const fs = require('fs')
const path = require('path')
const mammoth = require('../libs/mammoth')
const util = require('../misc/util')
const options = require('../config')
const logger = require('../misc/logger')

const ext = /\.docx$/i

async function handler(filename, { output }) {
  const otps = {
    convertImage: mammoth.images.imgElement(function (image) {
      return image.read('base64').then(function (imageBuffer) {
        return {
          src: 'data:' + image.contentType + ';base64,' + imageBuffer
        }
        // if (image.contentType !== 'image/x-emf') {
        //   return {
        //     src: 'data:' + image.contentType + ';base64,' + imageBuffer
        //   }
        // }
        // const buffer = Buffer.from(imageBuffer, 'base64')
        // const workingDir = path.join(output + '.temp')
        // if (!fs.existsSync(workingDir)) {
        //   fs.mkdirSync(workingDir, { recursive: true })
        // }
        // const filename = path.join(workingDir, `${new Date().getTime()}.emf`)
        // fs.writeFileSync(filename, buffer)
        // util.runCommandSync(
        //   path.join(options.root, `tools/emf2png.exe "${filename}"`)
        // )
        // try {
        //   const convertedBuffer = fs.readFileSync(filename + '.png')
        //   fs.rmSync(workingDir, { recursive: true, force: true })
        //   return {
        //     src: 'data:image/png;base64,' + convertedBuffer.toString('base64')
        //   }
        // } catch (e) {
        //   console.log(e)
        // }
      })
    })
  }
  try {
    const { value } = await mammoth.convertToHtml({ path: filename }, otps)
    fs.writeFileSync(output, value)
  } catch (e) {
    logger.error(e)
    fs.writeFileSync(output, `<div style="color: red;">打开失败: ${e.message}</div>`)
  }
  return { ext: '.html', mime: 'text/html' }
}

module.exports = {
  test: ext,
  handler: handler
}
