// Bundles the client into dist/ for same-origin delivery (embedded by web.go).
import fs from "node:fs";
import { browserNotices } from "./notices.mjs";
import { build } from "esbuild";

const { packages } = JSON.parse(fs.readFileSync("package-lock.json", "utf8"));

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
fs.copyFileSync("index.html", "dist/index.html");
