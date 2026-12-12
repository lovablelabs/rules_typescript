import assert from "node:assert/strict";
import { realpathSync } from "node:fs";
import { basename } from "node:path";
import { test } from "node:test";

test("runs on the default runtime without node_version", () => {
  assert.equal(basename(realpathSync(process.execPath)), "node");
});
