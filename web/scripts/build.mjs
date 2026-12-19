// Bundles the client into dist/ for same-origin delivery (embedded by web.go).
import fs from "node:fs";
import { createHash } from "node:crypto";
import { build } from "esbuild";

// Both packages carry the same reviewed MIT text.
const reviewedMIT = "bbcaaa447169c969087d38c3edc9ce44a6bd4f67152a8eed5aa9d43969e23edc";
const { packages } = JSON.parse(fs.readFileSync("package-lock.json", "utf8"));
const notices = new Set();
for (const [dir, pkg] of Object.entries(packages)) {
  if (!dir || pkg.dev) continue;
  const { license } = JSON.parse(fs.readFileSync(`${dir}/package.json`, "utf8"));
  const text = fs.readFileSync(`${dir}/LICENSE`, "utf8");
  const digest = createHash("sha256").update(text).digest("hex");
  if (license !== "MIT" || pkg.license !== license || digest !== reviewedMIT) {
    throw new Error(`${dir}: unreviewed license ${digest}`);
  }
  notices.add(text);
}

fs.rmSync("dist/assets", { recursive: true, force: true });
const { metafile } = await build({
  metafile: true,
  banner: { js: [...notices].map(text => `/*!\n${text}*/`).join("\n") },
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
