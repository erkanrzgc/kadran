import assert from "node:assert/strict";
import { test } from "node:test";

import { axisTop } from "../src/renderer/lib/request-columns.ts";

test("eksenin üstü sayıyı kapsar, ortası tam sayıdır", () => {
  assert.deepEqual([0, 1, 2, 3, 5, 10, 11, 26, 41, 4000, 4001].map(axisTop), [2, 2, 2, 4, 10, 10, 20, 40, 100, 4000, 10000]);
});
