import assert from "node:assert/strict";
import { test } from "node:test";

import type { Row, SiteResult } from "../src/renderer/lib/applications.ts";
import { cardOf } from "../src/renderer/lib/fleet.ts";
import { answerTimes, appCount, dailyDeployments, mergeTraffic, missingTraffic, platformState, requestsOf, statusBar } from "../src/renderer/lib/overview-detail.ts";
import type { Traffic, TrafficView } from "../src/renderer/lib/traffic.ts";

const row = (name: string, extra: Partial<Row> = {}): Row => ({ key: name, place: "server:a@b", label: "a", name, domain: `${name}.example.org`, state: "live", ...extra });
const open = (durationMs: number): SiteResult => ({ state: "open", durationMs });
const zeros = () => Array.from({ length: 60 }, () => 0);
const traffic = (last: number, apps: Traffic["apps"], pages: Traffic["pages"] = []): Traffic => ({
  at: 0, requests: [...zeros().slice(1), last], errors: zeros(), clientErrors: 0, codes: [], otherCodes: 0, streams: 0, timed: 0, averageUs: 0, p95Us: 0, pages, visitors: [], apps,
});
const view = (state: TrafficView["state"], t: Traffic | null): TrafficView => ({ state, traffic: t, readAt: t ? 1 : null });

test("son yedi takvim günü, en eski önce; bozuk ve eski kayıt sayılmaz", () => {
  const now = new Date(2026, 11, 28, 9, 0).getTime();
  const at = (day: number, state = "live") => ({ row: row("x"), release: { time: new Date(2026, 11, day, 23, 30).toISOString(), state, commit: "" } });
  const days = dailyDeployments([at(27), at(27, "failed"), at(22), at(21), { row: row("x"), release: { time: "bozuk", state: "live", commit: "" } }], now);
  assert.equal(days.length, 7);
  assert.deepEqual(days.map((d) => [d.ok, d.failed]), [[1, 0], [0, 0], [0, 0], [0, 0], [0, 0], [1, 1], [0, 0]]);
});

test("yanıt süresi yalnız yanıt veren sitelerden; yanıt yoksa null", () => {
  const checks = new Map<string, SiteResult>([["a", open(40)], ["b", open(20)], ["c", { state: "no_answer", durationMs: 5000 }], ["d", open(400)]]);
  assert.deepEqual(answerTimes([row("a"), row("b"), row("c"), row("d"), row("e")], checks), { median: 40, slowest: 400, values: [40, 20, 400] });
  assert.equal(answerTimes([row("c")], checks), null);
  assert.equal(answerTimes([], new Map()), null);
});

test("çift sayıda sitede ortanca iki orta değerin ortalaması", () => {
  assert.equal(answerTimes([row("a"), row("b")], new Map([["a", open(10)], ["b", open(31)]]))?.median, 21);
});

test("trafik toplamı yalnız okunan sunucuları sayar", () => {
  const merged = mergeTraffic(new Map([
    ["s1", view("live", traffic(5, [{ app: "web", count: 5, errors: 1 }], [{ app: "web", path: "/", count: 5 }]))],
    ["s2", view("live", traffic(2, [{ app: "web", count: 2, errors: 0 }], [{ app: "web", path: "/", count: 2 }]))],
    ["s3", view("signin", null)],
  ]));
  assert.equal(merged?.requests.at(-1), 7);
  assert.equal(merged?.total, 7);
  assert.equal(merged?.servers, 2);
  // Aynı adlı uygulama iki sunucuda iki ayrı satırdır.
  assert.deepEqual(merged?.pages.map((p) => [p.target, p.path, p.count]), [["s1", "/", 5], ["s2", "/", 2]]);
  assert.equal(mergeTraffic(new Map([["s3", view("signin", null)]])), null);
});

test("sitenin istek sayısı: ölçülmediyse null, okunan sunucuda istek yoksa 0", () => {
  const views = new Map([["a@b", view("live", traffic(3, [{ app: "web", count: 3, errors: 0 }]))]]);
  assert.equal(requestsOf(row("web"), views), 3);
  assert.equal(requestsOf(row("sessiz"), views), 0);
  assert.equal(requestsOf(row("web", { place: "server:c@d" }), views), null);
  assert.equal(requestsOf(row("web"), new Map([["a@b", view("failed", traffic(3, [{ app: "web", count: 3, errors: 0 }]))]])), null, "düşen okumanın sayısı");
  assert.equal(requestsOf(row("web", { place: "vercel", platform: "vercel" }), views), null);
});

test("sunucu yalnız ilk 50 uygulamayı bildirir: liste doluysa listede olmayan 0 sayılmaz", () => {
  const apps = (n: number) => Array.from({ length: n }, (_, i) => ({ app: `a${i}`, count: 1, errors: 0 }));
  assert.equal(requestsOf(row("web"), new Map([["a@b", view("live", traffic(9, apps(49)))]])), 0);
  assert.equal(requestsOf(row("web"), new Map([["a@b", view("live", traffic(9, apps(50)))]])), null);
  assert.equal(requestsOf(row("a7"), new Map([["a@b", view("live", traffic(9, apps(50)))]])), 1);
});

test("düşen okumanın eski sayıları canlı diye gösterilmez", () => {
  const live = view("live", traffic(5, []));
  assert.equal(mergeTraffic(new Map([["s1", live]]))?.stale, false);
  assert.equal(mergeTraffic(new Map([["s1", live], ["s2", view("failed", traffic(2, []))]]))?.stale, true);
  assert.equal(mergeTraffic(new Map([["s1", live], ["s2", view("failed", null)]]))?.stale, false);
});

test("trafik yoksa nedeni yazar; sonuçsuz sunucu sonsuza dek 'okunuyor' kalmaz", () => {
  const states = (...list: TrafficView["state"][]) => missingTraffic(new Map(list.map((state, i) => [`s${i}`, view(state, null)])), list.length);
  assert.equal(missingTraffic(new Map(), 0), "overview.traffic_signin");
  assert.equal(missingTraffic(new Map(), 1), "resource.loading");
  assert.equal(states("unsupported", "loading"), "resource.loading");
  assert.equal(states("unsupported", "failed"), "overview.traffic_failed");
  assert.equal(states("unsupported", "signin"), "overview.traffic_signin");
  assert.equal(states("unsupported"), "overview.traffic_unsupported");
});

test("okunamayan sunucunun uygulama sayısı 0 değildir; hatırlanan satırlar sayılır", () => {
  const profile = { name: "a", target: "a@b" };
  const locked = cardOf(profile, { failure: "sign in with \"kadran login\"" });
  assert.equal(appCount(locked, []), null);
  assert.equal(appCount(locked, [row("web"), row("api"), row("x", { place: "server:c@d" })]), 2);
  assert.equal(appCount(cardOf(profile, { apps: { apps: [] } }), []), 0);
});

test("platform ancak okununca bağlıdır", () => {
  assert.equal(platformState("vercel", { last: null, error: null }), "loading");
  assert.equal(platformState("vercel", { last: {}, error: null }), "connected");
  assert.equal(platformState("vercel", { last: null, error: "Sign in with vercel login." }), "signin");
  assert.equal(platformState("railway", { last: null, error: "Sign in with railway login." }), "signin");
  assert.equal(platformState("railway", { last: null, error: "Railway request timed out." }), "failed");
});

test("durum çubuğu payları toplamı verir, boş renk yazılmaz", () => {
  const checks = new Map<string, SiteResult>([["a", open(1)], ["b", { state: "no_answer", durationMs: 1 }]]);
  assert.deepEqual(statusBar([row("a"), row("b"), row("c", { locked: true })], checks), [{ tone: "bad", count: 1 }, { tone: "ok", count: 1 }, { tone: "muted", count: 1 }]);
  assert.deepEqual(statusBar([], checks), []);
});
