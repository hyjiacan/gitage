const fs = require("fs");
const path = require("path");
const mammoth = require("mammoth");
const xlsx = require("xlsx");
const { readFileContent } = require("../misc/util");
const util = require("../misc/util");
const options = require("../config");

const handlers = [
  {
    test: /\.docx$/i,
    async handler(filename, { output }) {
      const { value } = await mammoth.convertToHtml(
        {
          path: filename,
        },
        {
          convertImage: mammoth.images.imgElement(function (image) {
            return image.read("base64").then(function (imageBuffer) {
              if (image.contentType !== "image/x-emf") {
                return {
                  src: "data:" + image.contentType + ";base64," + imageBuffer,
                };
              }
              const buffer = Buffer.from(imageBuffer, "base64");
              const workingDir = path.join(output + ".temp");
              if (!fs.existsSync(workingDir)) {
                fs.mkdirSync(workingDir, { recursive: true });
              }
              const filename = path.join(
                workingDir,
                `${new Date().getTime()}.emf`
              );
              fs.writeFileSync(filename, buffer);
              util.runCommandSync(
                path.join(options.root, `tools/emf2png.exe "${filename}"`)
              );
              try {
                const convertedBuffer = fs.readFileSync(filename + ".png");
                fs.rmSync(workingDir, { recursive: true, force: true });
                return {
                  src:
                    "data:image/png;base64," +
                    convertedBuffer.toString("base64"),
                };
              } catch (e) {
                console.log(e);
              }
            });
          }),
        }
      );
      fs.writeFileSync(output, value);
      return { ext: ".html", mime: "text/html" };
    },
  },
  {
    test: /\.pdf$/i,
    handler(filename, { output }) {
      const content = fs.readFileSync(filename);
      fs.writeFileSync(output, content);
      return { ext: ".pdf", mime: "application/pdf" };
    },
  },
  {
    test: /\.xlsx?$/i,
    async handler(filename, { output }) {
      const tpl = await readFileContent(
        path.join(__dirname, "tpls/excel.html")
      );
      const names = [];
      const sheets = [];
      const workbook = xlsx.readFile(filename);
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
          const emptyRows = [];
          for (let j = 0; j < 16; j++) {
            emptyRows.push(
              "<tr><td></td><td></td><td></td><td></td><td></td><td></td><td></td><td></td></tr>"
            );
          }
          table = `<table class="table table-bordered table-sm">${emptyRows.join(
            ""
          )}</table>`;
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
    },
  },
  {
    test: /\.(jpg|jpeg|bmp|png|gif|svg)$/i,
    handler(filename, { output }) {
      const extname = filename.split(".").pop();
      const content = fs.readFileSync(filename);
      fs.writeFileSync(output, content);
      return { ext: extname, mime: `image/${extname}` };
    },
  },
  {
    test: /\.svg/i,
    size: 1024 * 100,
    handler(filename, { output }) {
      const extname = filename.split(".").pop();
      const content = fs.readFileSync(filename);
      fs.writeFileSync(output, content);
      return { ext: extname, mime: `image/svg+xml` };
    },
  },
  {
    test: /\.(txt|sql|java|cs|cpp|mm|h|c|js|css|log)/i,
    handler(filename, { output }) {
      const extname = filename.split(".").pop();
      const content = fs.readFileSync(filename);
      fs.writeFileSync(output, content, { encoding: "utf8" });
      return { ext: extname, mime: "text/plain" };
    },
  },
];

module.exports = handlers;
