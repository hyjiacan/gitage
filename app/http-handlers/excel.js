const path = require("path");
const fs = require("fs");
const xlsx = require("xlsx");
const logger = require('../misc/logger')
const { readFileContent } = require("../misc/util");

const ext = /\.xlsx?$/i;

const uppercaseRange = [65, 90]

function getSheetRef(sheet) {
  const min = []
  const max = []
  Object.keys(sheet).forEach(key => {
    const match = /^([A-Z]+)([0-9]+)$/.exec(key)
    if (!match) {
      return
    }
    let [_, col, row] = match
    row = parseInt(row)

    if (!max.length) {
      min[0] = col
      min[1] = row
      max[0] = col
      max[1] = row
      return
    }
    if (col < min[0]) {
      min[0] = col
    }
    if (row < min[1]) {
      min[1] = row
    }
    if (col > max[0]) {
      max[0] = col
    }
    if (row > max[1]) {
      max[1] = row
    }
  })
  return `${min.join('')}:${max.join('')}`
}

async function handler(filename, { output }) {
  const tpl = await readFileContent(path.join(__dirname, "tpls/excel.html"));
  const names = [];
  const sheets = [];
  let workbook
  try {
    workbook = xlsx.readFile(filename, { dateNF: 'yyyy-MM-dd' });
  } catch (e) {
    logger.error(e)
    fs.writeFileSync(output, `<div style="color: red;">打开失败: ${e.message}</div>`)
    return { ext: ".html", mime: "text/html" };
  }
  let i = 0;
  for (const sheetName of workbook.SheetNames) {
    const active = i ? "" : " active";
    const link = `<a href="javascript:" class="nav-link${active}">${sheetName}</a>`;
    names.push(
      `<li data-sheet="${i}" class="nav-item table-sheet--name">${link}</li>`
    );
    const sheet = workbook.Sheets[sheetName];
    let table;
    if (sheet["!ref"]) {
      // 处理行数问题
      // 某些情况下，得到的 !ref 值不准确
      sheet['!ref'] = getSheetRef(sheet)
      const html = xlsx.utils.sheet_to_html(sheet);
      // 取出中间的 table 部分
      table =
        '<table class="table table-bordered table-hover table-sm"' +
        html.substring(
          '<html><head><meta charset="utf-8"/><title>SheetJS Table Export</title></head><body><table'
            .length,
          html.length - "</body></html>".length
        );
    } else {
      //  <td> </td> 中间添加一个空格，以使界面能正常显示
      const row = "<tr>" + "<td></td>".repeat(8) + "</tr>";
      const emptyRows = row.repeat(16)
      table = `<table class="table table-bordered table-sm">${emptyRows}</table>`;
    }
    sheets.push(
      `<div data-sheet="${i}" class="table-responsive table-content--sheet${active}">${table}</div>`
    );
    i++;
  }
  fs.writeFileSync(
    output,
    tpl
      .replace("${names}", names.join(""))
      .replace("${sheets}", sheets.join(""))
  );
  return { ext: ".html", mime: "text/html" };
}

module.exports = {
  test: ext,
  handler: handler,
};
