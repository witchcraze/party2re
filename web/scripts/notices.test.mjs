import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { browserNotices } from "./notices.mjs";

test("review nested notices separately from nested packages", (t) => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "notices-"));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  for (const name of ["LICENSE", "package.json"]) {
    fs.copyFileSync(`node_modules/openapi-fetch/${name}`, `${dir}/${name}`);
  }
  const packages = { [dir]: { license: "MIT" }, [dir + "/absent"]: { devOptional: true } };
  fs.mkdirSync(`${dir}/node_modules/other`, { recursive: true });
  fs.writeFileSync(`${dir}/node_modules/other/LICENSE`, "separate package");
  assert.match(browserNotices(packages), /MIT License/);
  packages[dir].devOptional = true;
  fs.mkdirSync(`${dir}/vendor`);
  for (const name of ["NOTICE", "vendor/Copying.txt"]) {
    fs.writeFileSync(`${dir}/${name}`, "new terms");
    assert.throws(() => browserNotices(packages), /unreviewed license/);
    fs.unlinkSync(`${dir}/${name}`);
  }
});
