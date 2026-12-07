import { execFileSync } from "node:child_process";
import { isAbsolute } from "node:path";
import { test } from "node:test";
import { strict as assert } from "node:assert";
import { z } from "zod";

test("spawns the tool scoped to a package in its closure", () => {
  const tool = z.string().parse(process.env.RT_SCOPED_TOOL);
  assert.ok(isAbsolute(tool));
  assert.equal(execFileSync(tool, ["from", "ts_test"], { encoding: "utf8" }).trim(), "probe ran with from ts_test");
  assert.equal(process.env.RT_PROBE_TOOL, undefined);
});
