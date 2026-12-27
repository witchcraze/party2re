// Bundles the client into dist/ for same-origin delivery (embedded by web.go).
import fs from "node:fs";
import { browserNotices } from "./notices.mjs";
import { build } from "esbuild";

const { packages } = JSON.parse(fs.readFileSync("package-lock.json", "utf8"));

// Colours are named only in the tokens layer, and IDs never carry style (docs/architecture/browser-client.md).
const styles = fs.readFileSync("src/style.css", "utf8").replace(/@layer tokens \{[^]*?\n\}/, "").replace(/\/\*[^]*?\*\//g, "");
const stray = styles.match(/#[\w-]+|\b(?:rgb|hsl|hwb|lab|lch|oklab|oklch|color|color-mix|light-dark)a?\(|:[^;{}]*\b(?:black|white|gr[ae]y|red|green|blue|yellow|orange|purple|pink|cyan)\b/);
if (stray) throw new Error(`src/style.css: "${stray[0]}" belongs in the tokens layer`);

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

// The registration form's empty job options take their names from the job catalog.
const jobs = JSON.parse(fs.readFileSync("../internal/core/job/data/jobs.json", "utf8"));
const page = fs.readFileSync("index.html", "utf8").replace(/(<option value="(job-\d+)">)(?=<\/option>)/g, (_, option, id) => option + jobs.find((job) => job.id === id).name);
fs.writeFileSync("dist/index.html", page);
