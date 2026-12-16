import assert from "node:assert/strict";
import { realpathSync } from "node:fs";
import { basename } from "node:path";
import { test } from "node:test";

test("runs on the default runtime without js_runtime", () => {
  assert.equal(basename(realpathSync(process.execPath)), "node");
});

test("without the marked runtime's args_prefix", () => {
  assert.notEqual(process.title, "marked-runtime");
});
