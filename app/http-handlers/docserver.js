const axios = require("axios");
const FormData = require("form-data");
const fs = require("fs");
const path = require("path");

const uri = `http://172.16.3.13:50052/OfficeBox-Aspose/shiftFile`;

async function convert(filename) {
  const form = new FormData();
  form.append("inputFileName", path.basename(filename));
  form.append("outputFileName", "outputfilename");
  form.append("mime", "");
  form.append("externalCss", "");
  form.append("encoding", "GBK");
  const fileStream = fs.readFileSync(filename);
  form.append("sourcePath", fileStream, path.basename(filename));

  // Send form data with axios
  const response = await axios.post(uri, form, {
    headers: {
      ...form.getHeaders(),
    },
  });
  if (response.status !== 200) {
    throw new Error(response.statusMessage);
  }
  const result = response.data;
  if (!result.success) {
    throw new Error(result.message);
  }
  return result.data;
}

function store(data) {
  const items = Object.keys(data);
  
}

// module.exports = {
//     convert
// }

const file =
  "E:\\gitage\\projects\\hyjiacan\\zjg_docs\\master\\docs\\v1\\对象分析模块\\20230217基线推荐-全.docx";

convert(file)
  .then(store)
  .catch((e) => {
    console.error(e);
  });
