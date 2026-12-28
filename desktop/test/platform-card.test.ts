/** Servers sayfasındaki Vercel ve Railway kartları: hangi site, hangi durum, hangi sırayla. */
import assert from "node:assert/strict";
import { test } from "node:test";

import { cardSites, type CardSite } from "../src/renderer/lib/platform-card.ts";
import * as railway from "../src/renderer/lib/railway.ts";
import * as vercel from "../src/renderer/lib/vercel.ts";

const site = (name: string, tone: CardSite["tone"], at: number): CardSite => ({ name, state: "x", tone, at });

test("sorunlu site önce, sonra en yeni yayın; en çok üç satır, kalanı sayı", () => {
  const view = cardSites([site("eski", "ok", 10), site("yeni", "ok", 30), site("bozuk", "bad", 5), site("hiç", "muted", 0), site("kuruluyor", "warn", 20)]);
  assert.deepEqual(view.rows.map((r) => r.name), ["bozuk", "kuruluyor", "yeni"]);
  assert.equal(view.more, 2);
  assert.equal(view.tone, "bad");
  assert.equal(view.last, 30);
});

test("üç site sığar; boş listede yayın zamanı uydurulmaz", () => {
  assert.equal(cardSites([site("a", "ok", 1), site("b", "ok", 2), site("c", "ok", 3)]).more, 0);
  assert.equal(cardSites([site("a", "ok", 1), site("b", "muted", 0)]).tone, "ok");
  assert.deepEqual(cardSites([]), { rows: [], more: 0, tone: "muted", last: null });
  assert.equal(cardSites([site("a", "muted", 0)]).last, null);
});

test("Vercel: canlı yayının durumu; yayını olmayan site sönük", () => {
  const project = (state: string | null) => ({ id: "prj_a", name: "blog", address: "", production: state === null ? null : { id: "dpl_a", state, createdAt: 7, commitMessage: "", rollbackEligible: false } });
  assert.deepEqual(vercel.cardSite(project("READY")), { name: "blog", state: "vc.READY", tone: "ok", at: 7 });
  assert.equal(vercel.cardSite(project("ERROR")).tone, "bad");
  assert.equal(vercel.cardSite(project("BLOCKED")).tone, "bad");
  assert.equal(vercel.cardSite(project("BUILDING")).tone, "warn");
  assert.equal(vercel.cardSite(project("CANCELED")).tone, "muted");
  assert.deepEqual(vercel.cardSite(project("NEW_STATE")), { name: "blog", state: "NEW STATE", tone: "muted", at: 7 });
  assert.deepEqual(vercel.cardSite(project(null)), { name: "blog", state: "vc.none", tone: "muted", at: 0 });
});

test("Railway: durdurulan servis çalışıyor görünmez", () => {
  const service = (state: string, stopped = false, deployedAt = 9) => ({ key: "k", name: "web", project: "shop", environment: "production", address: "", state, stopped, deployedAt });
  assert.deepEqual(railway.cardSite(service("SUCCESS")), { name: "web", state: "rw.SUCCESS", tone: "ok", at: 9 });
  assert.deepEqual(railway.cardSite(service("SUCCESS", true)), { name: "web", state: "rw.STOPPED", tone: "muted", at: 9 });
  assert.equal(railway.cardSite(service("CRASHED")).tone, "bad");
  assert.equal(railway.cardSite(service("CRASHED", true)).tone, "bad");
  assert.equal(railway.cardSite(service("DEPLOYING")).tone, "warn");
  assert.equal(railway.cardSite(service("SLEEPING")).tone, "muted");
  assert.deepEqual(railway.cardSite(service("", false, 0)), { name: "web", state: "rw.none", tone: "muted", at: 0 });
});
