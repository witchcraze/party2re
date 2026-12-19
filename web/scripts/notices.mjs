import fs from "node:fs";
import { createHash } from "node:crypto";

const legalFile = /^(licen[cs]e|copying|notice|copyright|patents)([._-].*)?$/i;
// Both packages carry the same reviewed MIT text.
const reviewedMIT = "64899d1687b87ef4819cd59e29025fd5166b852cfbd6fb910ebb5c563423e564";

function legalPaths(dir, prefix = "") {
  const paths = [];
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (entry.isDirectory()) {
      if (entry.name !== "node_modules") {
        paths.push(...legalPaths(`${dir}/${entry.name}`, prefix + entry.name + "/"));
      }
    } else if (legalFile.test(entry.name)) {
      paths.push(prefix + entry.name);
    }
  }
  return paths;
}

export function browserNotices(packages) {
  const notices = new Set();
  for (const [dir, pkg] of Object.entries(packages)) {
    if (!dir || pkg.dev) continue;
    if ((pkg.devOptional || pkg.optional) && !fs.existsSync(dir)) continue;
    const { license } = JSON.parse(fs.readFileSync(`${dir}/package.json`, "utf8"));
    const files = legalPaths(dir).sort().map(name => [name, fs.readFileSync(`${dir}/${name}`, "utf8")]);
    const digest = createHash("sha256").update(JSON.stringify(files)).digest("hex");
    if (license !== "MIT" || pkg.license !== license || digest !== reviewedMIT) {
      throw new Error(`${dir}: unreviewed license ${digest}`);
    }
    for (const [, text] of files) notices.add(text);
  }
  return [...notices].map(text => `/*!\n${text}*/`).join("\n");
}
