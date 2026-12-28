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

test("gizlenecek bir değer yazılmışsa satır öneriye gitmez", () => {
  for (const line of ["app update -env TOKEN=sir", "app create -build-arg K=sir web", "login 123456", "db delete web 123456"]) assert.equal(wantsSuggestions({ ...ready, line }), false, line);
  for (const line of ["app update -en", "login ", "session policy ", "app update -branch main"]) assert.equal(wantsSuggestions({ ...ready, line }), true, line);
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
  const picked = (line: string, word: string) => choose(line, word, line.length).line;
  assert.equal(picked("ap", "app"), "app ");
  assert.equal(picked("app l", "list"), "app list ");
  assert.equal(picked("app ", "list"), "app list ");
  assert.equal(picked("", "status"), "status ");
});

test("Tab satırın ortasında istendiyse seçilen aday oraya girer, gerisi durur", () => {
  assert.deepEqual(choose("app li web", "list", 6), { line: "app list web", cursor: 9 });
  assert.deepEqual(choose("app web", "list", 4), { line: "app list web", cursor: 9 });
});

test("geç gelen Tab yanıtı değişmiş satıra uygulanmaz", async () => {
  const hook = await readFile(new URL("../src/renderer/hooks/useConsole.ts", import.meta.url), "utf8");
  const body = /const complete = useCallback\(([\s\S]*?)\n  \);/.exec(hook)![1]!;
  const guard = body.indexOf("if (live.current.history !== history || !still()) return null;");
  assert.ok(guard > 0 && guard < body.indexOf("pin(") && guard < body.indexOf("setHistory("), "yanıt uygulanmadan önce satır denetlenir");
  const secret = body.indexOf("if (hasSecret(text)) return null;");
  assert.ok(secret > 0 && secret < body.indexOf("bridge.consoleComplete("), "gizli değerli satır Tab ile de gönderilmez");
});

test("yazarken sunucuya bağlanılmaz: öneri sunucu adı olmadan sorulur", async () => {
  const hook = await readFile(new URL("../src/renderer/hooks/useSuggestions.ts", import.meta.url), "utf8");
  assert.deepEqual(hook.match(/consoleComplete\([^)]*\)/g), ['consoleComplete("", line, line.length)']);
});

test("başlangıç komutları yalnız okur", () => {
  assert.deepEqual([...STARTERS], ["/help", "status", "app list", "audit list"]);
});
