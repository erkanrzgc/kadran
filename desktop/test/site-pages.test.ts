import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { join } from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

import { afterRemoval, removeAppLine } from "../src/renderer/lib/app-jobs.ts";
import { MAX_TEXT, MAX_TITLE, maintenanceLine, pageLine, validPage } from "../src/renderer/lib/site-pages.ts";

test("bakım satırı açar ve kapatır", () => {
  assert.equal(maintenanceLine("blog", true), "app update -maintenance blog");
  assert.equal(maintenanceLine("blog", false), "app update -maintenance=false blog");
  assert.throws(() => maintenanceLine("-x", true));
});

test("sayfa metni tek komutta, tırnaklanarak gider", () => {
  assert.equal(pageLine("blog", "maintenance", { title: "Back soon", text: "We're moving" }), `app update -maintenance-title 'Back soon' -maintenance-text "We're moving" blog`);
  assert.equal(pageLine("blog", "error", { title: "Oops", text: "" }), "app update -error-title Oops -error-text= blog");
  assert.equal(pageLine("blog", "error", { title: "", text: "" }), "app update -error-title= -error-text= blog");
});

test("sunucunun reddedeceği metin hazırlanmaz", () => {
  assert.ok(validPage({ title: "ş".repeat(MAX_TITLE), text: "x".repeat(MAX_TEXT) }));
  for (const bad of [{ title: "", text: "a" }, { title: " ", text: "" }, { title: "a\nb", text: "" }, { title: "a\u202eb", text: "" }, { title: "a\u00a0b", text: "" }, { title: "x".repeat(MAX_TITLE + 1), text: "" }, { title: "a", text: "x".repeat(MAX_TEXT + 1) }]) {
    assert.equal(validPage(bad), false, JSON.stringify(bad));
    assert.throws(() => pageLine("blog", "error", bad));
  }
});

test("sınırlar ve hazır sözler sunucununkiyle aynı", async () => {
  const root = fileURLToPath(new URL("../..", import.meta.url));
  const rules = await readFile(join(root, "internal/proxydrv/pages.go"), "utf8");
  assert.match(rules, new RegExp(`MaxPageTitle = ${MAX_TITLE}\\b`));
  assert.match(rules, new RegExp(`MaxPageText  = ${MAX_TEXT}\\b`));
  const words = await readFile(join(root, "internal/deploy/pages.go"), "utf8");
  for (const word of ["Down for maintenance", "Please try again in a few minutes."]) assert.ok(words.includes(word), word);
});

test("kaldırma tek komut; veri silme ancak birincisi bitince ve yalnız istenince", () => {
  assert.equal(removeAppLine("blog", "keep"), "app delete -live -services blog");
  assert.equal(removeAppLine("blog", "delete"), "app delete -live -services -skip-backup blog");
  assert.equal(afterRemoval(removeAppLine("blog", "delete")), "leftovers remove blog");
  for (const line of [removeAppLine("blog", "keep"), "app delete blog", "app delete -live blog", "app delete -services -skip-backup"]) assert.equal(afterRemoval(line), null, line);
});
