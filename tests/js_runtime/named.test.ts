import assert from "node:assert/strict";
import { realpathSync } from "node:fs";
import { basename } from "node:path";
import { test } from "node:test";

test('runs on the runtime of js_runtime = "marked"', () => {
  assert.equal(basename(realpathSync(process.execPath)), "marked_node");
});

test("with that runtime's args_prefix", () => {
  assert.equal(process.title, "marked-runtime");
});
