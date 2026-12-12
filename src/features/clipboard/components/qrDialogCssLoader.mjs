import fs from "node:fs";
const qrDialogCss = fs.readFileSync(
  new URL("../styles/qr-code-dialog.css", import.meta.url),
  "utf-8"
);
export default qrDialogCss;
