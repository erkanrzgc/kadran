import assert from "node:assert/strict";
import { test } from "node:test";

import type { Row } from "../src/renderer/lib/applications.ts";
import { find, fold, searchItems, step, type SearchItem } from "../src/renderer/lib/search.ts";

const t = (key: string, params?: Record<string, string | number>) => [key, ...Object.values(params ?? {})].join(" ");
const row = (name: string, domain = "", platform?: "vercel"): Row => ({ key: name, place: "server:x", label: platform ? "Vercel" : "hetzner", name, domain, state: "live", ...(platform ? { platform } : {}) });
const items = searchItems({
  rows: [row("portfolio", "kadran.example.org"), row("web"), row("Işıklı Site", "", "vercel")],
  profiles: [{ name: "hetzner", target: "kadran-client@203.0.113.7", provider: "hetzner" }],
  platforms: ["vercel"],
  dark: false,
  consoleOpen: false,
}, t);
const labels = (query: string) => find(items, query).map((item) => item.label);

test("her uygulama, sunucu, platform ve sayfa bulunur; eylemler sunucu başına", () => {
  assert.equal(new Set(items.map((item) => item.key)).size, items.length, "anahtarlar tekrar ediyor");
  assert.deepEqual(items.filter((item) => item.group === "apps").map((item) => item.go), [{ to: "app", key: "portfolio" }, { to: "app", key: "web" }, { to: "app", key: "Işıklı Site" }]);
  assert.deepEqual(items.filter((item) => item.group === "servers").map((item) => item.label), ["hetzner", "Vercel"]);
  assert.ok(items.some((item) => item.go.to === "settings" && item.go.section === "updates"));
  assert.deepEqual(items.filter((item) => item.go.to === "new_app").map((item) => item.label), ["search.new_app hetzner"]);
  assert.ok(items.some((item) => item.label === "search.dark"), "açık temada koyuya geçiş önerilir");
  assert.ok(items.some((item) => item.label === "console.open"), "konsol kapalıyken açma önerilir");
});

test("alan adı ve yerle de bulunur; bütün sözcükler geçmeli", () => {
  assert.equal(labels("example.org")[0], "portfolio");
  assert.deepEqual(labels("portfolio hetzner"), ["portfolio"]);
  assert.deepEqual(labels("portfolio vercel"), []);
  assert.deepEqual(labels("yok böyle bir şey"), []);
});

test("Türkçe harfler ve büyük/küçük harf fark etmez", () => {
  assert.equal(fold("IŞIK"), fold("ışık"));
  assert.equal(fold("İstanbul"), "istanbul");
  for (const query of ["işıklı", "ISIKLI", "ışıklı site"]) assert.deepEqual(labels(query), ["Işıklı Site"]);
});

test("adı aranan sözle başlayan önce gelir, grup başına sekiz satır kalır", () => {
  const many = Array.from({ length: 12 }, (_, i): SearchItem => ({ key: `${i}`, group: "apps", label: i === 11 ? "web" : `my-web-${i}`, detail: "", icon: "layers", go: { to: "app", key: `${i}` } }));
  const found = find(many, "web");
  assert.equal(found.length, 8);
  assert.equal(found[0]?.label, "web");
  assert.equal(found[1]?.label, "my-web-0");
});

test("boş aramada her gruptan satır var", () => {
  assert.deepEqual([...new Set(find(items, "  ").map((item) => item.group))], ["apps", "servers", "pages", "actions"]);
});

test("ok tuşları uçlarda döner", () => {
  assert.equal(step(0, "ArrowDown", 3), 1);
  assert.equal(step(2, "ArrowDown", 3), 0);
  assert.equal(step(0, "ArrowUp", 3), 2);
  assert.equal(step(1, "End", 3), 2);
  assert.equal(step(2, "Home", 3), 0);
  assert.equal(step(1, "a", 3), 1);
  assert.equal(step(0, "ArrowDown", 0), 0);
});
