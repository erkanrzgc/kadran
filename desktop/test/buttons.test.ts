/** Her düğmenin bir adı olmalı; o ada basıldığını duman testi denetler (test/smoke/button-inventory.ts). */
import assert from "node:assert/strict";
import { test } from "node:test";

import { sourceButtons } from "./smoke/button-inventory.ts";

test("her düğmenin sabit bir adı var", async () => {
  const list = await sourceButtons();
  assert.ok(list.length > 100, `yalnız ${list.length} düğme bulundu: tarama bozulmuş olabilir`);
  assert.deepEqual(list.filter((b) => b.id === null).map((b) => b.where), []);
});
