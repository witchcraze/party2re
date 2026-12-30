// Bundles the client into dist/ for same-origin delivery (embedded by web.go).
import fs from "node:fs";
import { browserNotices } from "./notices.mjs";
import { build } from "esbuild";

const { packages } = JSON.parse(fs.readFileSync("package-lock.json", "utf8"));

// Colours are named only in the tokens layer, and IDs never carry style (docs/architecture/browser-client.md).
const styles = fs.readFileSync("src/style.css", "utf8").replace(/\/\*[^]*?\*\//g, "").replace(/@layer tokens \{[^]*?\n\}/, "");
const painted = /(?<![\w-])(--[\w-]+|[\w-]*color|background(?:-image)?|border(?:-(?:top|right|bottom|left|block|inline)(?:-(?:start|end))?)?|outline|fill|stroke|(?:box|text)-shadow|text-decoration)\s*:\s*([^;{}]+)/gi;
for (const [declaration, , value] of styles.matchAll(painted)) {
  const rest = value.replace(/var\(--[\w-]+\)|\b(?:none|inherit|transparent|currentcolor|solid|dashed|dotted|underline)\b|!important|[\d.]+(?:px|rem|%)?/gi, "").trim();
  if (rest) throw new Error(`src/style.css: "${declaration.trim()}" needs a colour token instead of "${rest}"`);
}
const id = styles.match(/#[\w-]+/);
if (id) throw new Error(`src/style.css: style a class instead of the ID "${id[0]}"`);

fs.rmSync("dist/assets", { recursive: true, force: true });
const { metafile } = await build({
  metafile: true,
  banner: { js: browserNotices(packages) },
  entryPoints: { app: "src/main.ts" },
  bundle: true,
  minify: true,
  format: "esm",
  target: "es2022",
  outdir: "dist/assets",
  logLevel: "info",
});
for (const input of Object.keys(metafile.inputs)) {
  const dir = input.match(/^node_modules\/(?:.*\/node_modules\/)?(?:@[^/]+\/)?[^/]+/)?.[0];
  if (dir && (!packages[dir] || packages[dir].dev)) {
    throw new Error(`${input}: bundle dependency missing from runtime license review`);
  }
}

// The registration form's empty job options take their names, and which stats a level raises most and least, from the job catalog.
const jobs = JSON.parse(fs.readFileSync("../internal/core/job/data/jobs.json", "utf8"));
const page = fs.readFileSync("index.html", "utf8").replace(/<option value="(job-\d+)"><\/option>/g, (_, id) => {
  const job = jobs.find((entry) => entry.id === id);
  const grown = (fits) => ["hp", "mp", "attack", "defense", "agility"].filter((stat) => fits(job[`${stat}_growth`])).join(" ");
  return `<option value="${id}" data-fast="${grown((most) => most >= 4)}" data-slow="${grown((most) => most <= 1)}">${job.name}</option>`;
});
fs.writeFileSync("dist/index.html", page);
