const fs = require('fs')
const path = require('path')
const mammoth = require('mammoth')
const xlsx = require('xlsx')
const {readFileContent} = require('../misc/util')

const handlers = [{
  test: /\.docx$/i,
  async handler(filename, {output}) {
    const {value} = await mammoth.convertToHtml({path: filename})
    fs.writeFileSync(output, value)
    return {ext: '.html', mime: 'text/html'}
  }
}, {
  test: /\.pdf$/i,
  handler(filename, {output}) {
    const content = fs.readFileSync(filename)
    fs.writeFileSync(output, content)
    return {ext: '.pdf', mime: 'application/pdf'}
  }
}, {
  test: /\.xlsx?$/i,
  async handler(filename, {output}) {
    const tpl = await readFileContent(path.join(__dirname, 'tpls/excel.html'))
    const names = []
    const sheets = []
    const workbook = xlsx.readFile(filename)
    let i = 0
    for (const sheetName of workbook.SheetNames) {
      const active = i ? '' : ' active'
      names.push(`<li data-sheet="${i}" class="table-sheet--name${active}">${sheetName}</li>`)
      const html = xlsx.utils.sheet_to_html(workbook.Sheets[sheetName])
      // 取出中间的 table 部分
      const table = html.substring(
        '<html><head><meta charset="utf-8"/><title>SheetJS Table Export</title></head><body>'.length,
        html.length - '</body></html>'.length
      )
      sheets.push(`<div data-sheet="${i}" class="table-content--sheet${active}">${table}</div>`)
      i++
    }
    fs.writeFileSync(output, tpl.replace('${names}', names.join('')).replace('${sheets}', sheets.join('')))
    return {ext: '.html', mime: 'text/html'}
  }
}]

module.exports = handlers
