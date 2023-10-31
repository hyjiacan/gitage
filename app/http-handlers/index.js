const fs = require("fs");
const word = require('./word');
const excel = require('./excel');
const xmind = require('./xmind');

const handlers = [
  word,
  excel,
  xmind,
  {
    test: /\.pdf$/i,
    handler(filename, { output }) {
      const content = fs.readFileSync(filename);
      fs.writeFileSync(output, content);
      return { ext: ".pdf", mime: "application/pdf" };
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
    test: /\.(txt|sql|java|cs|cpp|mm|h|c|js|css|log|json)/i,
    handler(filename, { output }) {
      const extname = filename.split(".").pop();
      const content = fs.readFileSync(filename);
      const lines = [
        '```' + extname,
        content,
        '```'
      ]
      fs.writeFileSync(output, lines.join('\n'), { encoding: "utf8" });
      return { ext: extname, mime: "text/plain" };
    },
  },
];

module.exports = handlers;
