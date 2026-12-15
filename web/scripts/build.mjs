// Bundles the client into dist/ for same-origin delivery (embedded by web.go).
import fs from "node:fs";
import { build } from "esbuild";

fs.rmSync("dist/assets", { recursive: true, force: true });
await build({
  entryPoints: { app: "src/main.ts" },
  bundle: true,
  minify: true,
  format: "esm",
  target: "es2022",
  outdir: "dist/assets",
  logLevel: "info",
});
fs.copyFileSync("index.html", "dist/index.html");
