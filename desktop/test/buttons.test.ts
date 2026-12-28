/** Her düğmenin bir adı olmalı; o ada basıldığını duman testi denetler (test/smoke/button-inventory.ts). */
import assert from "node:assert/strict";
import { test } from "node:test";

import { sourceButtons } from "./smoke/button-inventory.ts";

test("her düğmenin sabit bir adı var", async () => {
  const list = await sourceButtons();
  assert.ok(list.length > 100, `yalnız ${list.length} düğme bulundu: tarama bozulmuş olabilir`);
  assert.deepEqual(list.filter((b) => b.id === null).map((b) => b.where), []);
});

test("kutulu her düğmede metnin yanında simge var", async () => {
  // Vazgeçme düğmeleri ve oturum süresi seçenekleri bilerek yalnız metin.
  const text = /-cancel$|^sign-in-$/;
  const bare = (await sourceButtons()).filter((b) => b.bare && !text.test(b.id ?? ""));
  assert.deepEqual(bare.map((b) => `${b.id} (${b.where})`), []);
});
