import assert from "node:assert/strict";
import { test } from "node:test";

import { axisTop, columns } from "../src/renderer/lib/request-columns.ts";

test("saniyeler sütunlara toplanır, en yenisi sonda", () => {
  assert.deepEqual(columns([1, 2, 3, 4, 5], [0, 1, 0, 0, 2], 2), [{ ago: 5, all: 3, errors: 1 }, { ago: 3, all: 7, errors: 0 }, { ago: 1, all: 5, errors: 2 }]);
  assert.deepEqual(columns([], [], 2), []);
});

test("eksenin üstü sayıyı kapsar, ortası tam sayıdır", () => {
  assert.deepEqual([0, 1, 2, 3, 5, 10, 11, 26, 41, 4000, 4001].map(axisTop), [2, 2, 2, 4, 10, 10, 20, 40, 100, 4000, 10000]);
});
