import assert from "node:assert/strict";
import { realpathSync } from "node:fs";
import { basename } from "node:path";
import { test } from "node:test";

test("runs on the runtime of node_version = \"marked\"", () => {
  assert.equal(basename(realpathSync(process.execPath)), "marked_node");
});
