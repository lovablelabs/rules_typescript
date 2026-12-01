import { expect, test } from "vitest";

import { marker } from "../kept/marker";
import { second } from "../kept/second";

test("modules of one directory moved under two scopes' directories each keep their own scope", () => {
  expect(marker + second).toBe(6);
});
