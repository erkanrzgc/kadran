/**
 * Konsol geçmişi gezintisi: ↑ son satır, ↑↑ bir öncekisi, ↓ yazılmakta olan
 * taslağa döner. Geçmişin kendisi Go'dan gelir (arıtılmış); burada yalnız gezinti.
 */

import { test } from "node:test";
import assert from "node:assert/strict";

import { createHistory, current, edit, loaded, move, prepared, retarget } from "../src/renderer/lib/consoleHistory.ts";

test("consoleHistory navigates", () => {
  let h = edit(createHistory(["status", "app list", "logs web"]), "dep");
  h = move(h, "up");
  assert.equal(current(h), "logs web");
  h = move(h, "up");
  assert.equal(current(h), "app list");
  h = move(h, "down");
  assert.equal(current(h), "logs web");
  h = move(h, "down");
  assert.equal(current(h), "dep");
  assert.equal(current(move(h, "down")), "dep");
});

test("consoleHistory stops at the oldest line and with an empty history", () => {
  let h = createHistory(["bir", "iki"]);
  for (let i = 0; i < 5; i++) h = move(h, "up");
  assert.equal(current(h), "bir");
  const none = createHistory([]);
  assert.equal(move(none, "up"), none);
  assert.equal(current(none), "");
});

test("consoleHistory typing after a recall makes that text the draft", () => {
  let h = move(createHistory(["status"]), "up");
  h = edit(h, "status -s web");
  assert.equal(current(h), "status -s web");
  h = move(h, "up");
  assert.equal(current(h), "status");
  h = move(h, "down");
  assert.equal(current(h), "status -s web");
});

test("consoleHistory never mutates the previous state", () => {
  const before = createHistory(["a", "b"]);
  const snapshot = JSON.stringify(before);
  move(before, "up");
  edit(before, "x");
  assert.equal(JSON.stringify(before), snapshot);
});

const PROD = { server: "prod", target: "a@prod" };
const TEST = { server: "test", target: "b@test" };
const restore = { line: "db restore shop 20261226T223000Z", ...TEST, database: true };

test("sunucu değişince eski sunucunun geçmişi hemen gider, yazılan taslak kalır", () => {
  const h = retarget(move(edit(loaded(retarget(createHistory([]), PROD), PROD, ["app delete shop"]), "stat"), "up"), TEST);
  assert.equal(current(h), "stat");
  assert.equal(current(move(h, "up")), "stat");
  assert.equal(loaded(h, PROD, ["app delete shop"]), h);
  assert.equal(retarget(h, TEST), h);
});

test("hazırlanan satır adın yeni sahibine geçmez", () => {
  const h = prepared(retarget(createHistory([]), TEST), restore);
  assert.equal(current(retarget(h, TEST)), restore.line);
  assert.equal(current(retarget(h, PROD)), "");
  assert.equal(current(retarget(h, { ...TEST, target: "c@other" })), "");
  // Sunucuyla birlikte hazırlanan satır, hedef değişimini geçer.
  assert.equal(retarget(prepared(retarget(createHistory([]), PROD), restore), TEST).prepared, restore);
});

test("aynı metin hazırlığı bozmaz, değişen metin bozar", () => {
  const h = prepared(createHistory([]), restore);
  assert.equal(edit(h, restore.line).prepared, restore);
  assert.equal(edit(h, restore.line + " ").prepared, undefined);
});

test("geç gelen geçmiş seçili satırı değiştirmez", () => {
  const base = loaded(retarget(createHistory([]), TEST), TEST, ["status", "app list"]);
  const h = move(prepared(base, restore), "up");
  assert.equal(current(loaded(h, TEST, ["status", "app list", "logs web"])), "app list");
  assert.equal(current(loaded(h, TEST, ["other"])), "app list");
  assert.equal(current(move(loaded(edit(h, "x"), TEST, ["logs web"]), "up")), "logs web");
});
