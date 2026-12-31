import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { readFile, readdir } from "node:fs/promises";
import { dirname, join } from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

import { CATEGORIES, LETTER_ONLY, categoryCounts, domainOf, fitOf, installLine, searchCatalog, showsVynk, sizeText, VYNK, type CatalogApp } from "../src/renderer/lib/catalog.ts";
import type { FleetCard } from "../src/renderer/lib/fleet.ts";

const desktop = join(dirname(fileURLToPath(import.meta.url)), "..");

const app = (id: string, name: string, over: Partial<CatalogApp> = {}): CatalogApp => ({
  id, name, about: { en: `${name} in English`, tr: `${name} Türkçe` }, category: "tools", version: "1", commit: "c".repeat(40), memory_mb: 512, download_mb: 100, disk_mb: 400,
  arch: ["amd64", "x86_64"], needs: [], parts: [], keeps_data: false, login: "signup", ...over,
});
const ids = (list: readonly CatalogApp[]) => list.map((a) => a.id);

const list = [
  app("grafana", "Grafana", { category: "monitoring", about: { en: "Charts for your numbers", tr: "Sayılarınız için çizelgeler" } }),
  app("n8n", "n8n", { category: "automation" }),
  app("gitea", "Gitea", { category: "development", about: { en: "Your own GitHub", tr: "Kendi GitHub'ınız" } }),
  app("adminer", "Adminer"),
];

test("arama adı uyanı önce, yalnız açıklaması uyanı sonra verir; iki dilde de bulur", () => {
  assert.deepEqual(ids(searchCatalog([...list, app("charts", "Charts")], "charts", "")), ["charts", "grafana"]);
  assert.deepEqual(ids(searchCatalog(list, "ÇİZELGE", "")), ["grafana"]);
  assert.deepEqual(ids(searchCatalog(list, "github kendi", "")), ["gitea"]);
  assert.deepEqual(ids(searchCatalog(list, "yok-boyle", "")), []);
});

test("arama boşken çok aranan uygulamalar önde, kalanı ada göre sıralı", () => {
  assert.deepEqual(ids(searchCatalog(list, " ", "")), ["n8n", "grafana", "gitea", "adminer"]);
  assert.deepEqual(ids(searchCatalog(list, "", "monitoring")), ["grafana"]);
  assert.deepEqual(categoryCounts(list).map((c) => `${c.name}:${c.count}`), ["automation:1", "development:1", "monitoring:1", "tools:1"]);
});

const card = (host: Record<string, unknown> | null) => ({ status: host && { host } }) as unknown as FleetCard;
const GB = 1024 ** 3;

test("sığma denetimi yetmeyen kaynağı söyler, okunamayanı sığıyor saymaz", () => {
  const host = { architecture: "amd64", memory_available_bytes: String(GB), disk_available_bytes: String(GB) };
  assert.equal(fitOf(list[0]!, card(host)), "fits");
  assert.equal(fitOf(list[0]!, card({ ...host, architecture: "" })), "unknown");
  assert.equal(fitOf(app("arm", "Arm", { arch: ["arm64", "aarch64"] }), card({ ...host, architecture: "aarch64" })), "fits");
  assert.equal(fitOf(list[0]!, card({ ...host, architecture: "x86_64" })), "fits");
  assert.equal(fitOf(list[0]!, card({ ...host, architecture: "arm64" })), "arch");
  assert.equal(fitOf(list[0]!, card({ ...host, memory_available_bytes: String(511 * 1024 ** 2) })), "memory");
  assert.equal(fitOf(list[0]!, card({ ...host, disk_available_bytes: String(399 * 1024 ** 2) })), "disk");
  assert.equal(fitOf(list[0]!, card({ ...host, disk_available_bytes: "0" })), "unknown");
  assert.equal(fitOf(list[0]!, card(null)), "unknown");
  assert.equal(fitOf(list[0]!, undefined), "unknown");
});

test("alan adı yapıştırılan adresten çıkar; komuta başka hiçbir şey giremez", () => {
  assert.equal(domainOf(" https://Notes.Example.com/login "), "notes.example.com");
  for (const bad of ["", "localhost", "notes", "-a.example.com", "a..b.com", "a.example.com -env X=1", "a.example.com;rm", "10.0.0.1", "a b.com", "é.com"]) {
    assert.equal(domainOf(bad), null, bad);
  }
  assert.equal(installLine(list[1]!, "n8n.example.com", "n8n"), "app install -domain n8n.example.com n8n");
  assert.equal(installLine(list[1]!, "n8n.example.com", "work-n8n"), "app install -domain n8n.example.com -name work-n8n n8n");
});

test("boyutlar yuvarlak yazılır", () => {
  assert.deepEqual([64, 512, 1024, 1536, 2048].map(sizeText), ["64 MB", "512 MB", "1 GB", "1.5 GB", "2 GB"]);
});

test("her hazır uygulamanın ve servisin gerçek logosu, bilinen kategorisi ve kayıtlı kaynağı var", async () => {
  const catalog = join(desktop, "..", "internal", "catalog");
  const recipes = join(catalog, "apps");
  const namesIn = async (dir: string) => (await readdir(join(catalog, dir))).map((f) => f.replace(/\.json$/, "")).filter((name) => !LETTER_ONLY.includes(name));
  const listed = await namesIn("apps");
  const names = [...new Set([...listed, ...await namesIn("services"), VYNK.id])].sort();
  for (const name of listed) {
    const recipe = JSON.parse(await readFile(join(recipes, `${name}.json`), "utf8")) as { category: string };
    assert.ok((CATEGORIES as readonly string[]).includes(recipe.category), `${name}: ${recipe.category}`);
  }
  const logos = join(desktop, "public", "logos", "apps");
  assert.deepEqual((await readdir(logos)).map((f) => f.replace(/\.webp$/, "")).sort(), names);
  const record = JSON.parse(await readFile(join(desktop, "scripts", "app-logos.json"), "utf8")) as Record<string, { source: string; sha256: string }>;
  for (const name of names) {
    assert.ok(record[name]?.source.startsWith("https://"), `${name}: kaynağı yok`);
    assert.equal(createHash("sha256").update(await readFile(join(logos, `${name}.webp`))).digest("hex"), record[name]!.sha256, name);
  }
});

test("Vynk kartı: kendi kategorisinde ve aramada görünür", () => {
  const about = "Password manager for this computer";
  assert.deepEqual([showsVynk(about, "", ""), showsVynk(about, "", "security"), showsVynk(about, "PASSWORD", "")], [true, true, true]);
  assert.deepEqual([showsVynk(about, "", "media"), showsVynk(about, "uptime", ""), showsVynk(about, "vynk", "media")], [false, false, false]);
});
