/** Yazarken görünen öneriler: ne zaman sorulur, ne gösterilir, seçince satır ne olur. */

import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";

import { choose, offered, STARTERS, suggestionKey, SUGGESTIONS_MAX, wantsSuggestions, type PromptState } from "../src/renderer/lib/consoleSuggest.ts";

const ready: PromptState = { open: true, line: "ap", busy: false, held: false, awaitingInput: false };

test("öneri yalnız boşta ve yazılan satır için sorulur; kod sorulurken asla", () => {
  assert.equal(wantsSuggestions(ready), true);
  assert.equal(wantsSuggestions({ ...ready, line: "" }), false);
  assert.equal(wantsSuggestions({ ...ready, line: "   " }), false);
  assert.equal(wantsSuggestions({ ...ready, open: false }), false);
  assert.equal(wantsSuggestions({ ...ready, busy: true }), false);
  assert.equal(wantsSuggestions({ ...ready, held: true }), false);
  assert.equal(wantsSuggestions({ ...ready, awaitingInput: true }), false);
});

test("tam yazılmış tek aday gösterilmez, liste sınırlı", () => {
  assert.deepEqual(offered("ap", ["app"]), ["app"]);
  assert.deepEqual(offered("status", ["status"]), []);
  assert.deepEqual(offered("app list", ["list"]), []);
  assert.deepEqual(offered("app l", ["list"]), ["list"]);
  const many = Array.from({ length: 30 }, (_, i) => `a${i}`);
  assert.equal(offered("a", many).length, SUGGESTIONS_MAX);
});

test("adaylar sunucusuna ve satırına aittir", () => {
  assert.equal(suggestionKey("hetzner", "deploy "), suggestionKey("hetzner", "deploy "));
  assert.notEqual(suggestionKey("hetzner", "deploy "), suggestionKey("gcp", "deploy "));
  assert.notEqual(suggestionKey("a", "b c"), suggestionKey("a b", "c"));
});

test("seçilen aday son sözcüğün yerine geçer ve boşlukla biter", () => {
  assert.equal(choose("ap", "app"), "app ");
  assert.equal(choose("app l", "list"), "app list ");
  assert.equal(choose("app ", "list"), "app list ");
  assert.equal(choose("", "status"), "status ");
});

test("yazarken sunucuya bağlanılmaz: öneri sunucu adı olmadan sorulur", async () => {
  const hook = await readFile(new URL("../src/renderer/hooks/useSuggestions.ts", import.meta.url), "utf8");
  assert.deepEqual(hook.match(/consoleComplete\([^)]*\)/g), ['consoleComplete("", line, line.length)']);
});

test("başlangıç komutları yalnız okur", () => {
  assert.deepEqual([...STARTERS], ["/help", "status", "app list", "audit list"]);
});
