import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import { codeClass, duration, parseTraffic, STALE_MS, summary, trafficFailure, trafficView, type Traffic } from "../src/renderer/lib/traffic.ts";

const file = join(dirname(fileURLToPath(import.meta.url)), "fixtures", "traffic.json");
const raw = async () => JSON.parse(await readFile(file, "utf8")) as Record<string, unknown>;
const zeros = (): number[] => new Array<number>(60).fill(0);
const quiet = (over: Partial<Traffic> = {}): Traffic => ({
  at: 0, requests: zeros(), errors: zeros(), clientErrors: 0, codes: [], otherCodes: 0, streams: 0, timed: 0, averageUs: 0, p95Us: 0, pages: [], visitors: [], apps: [], ...over,
});

test("the server's own answer is read field by field", async () => {
  const t = parseTraffic(await raw());
  assert.equal(t.at, 1791633600000);
  assert.equal(t.requests.length, 60);
  assert.deepEqual(t.requests.slice(0, 3), [5, 6, 7]);
  assert.equal(t.errors[41], 4);
  assert.deepEqual(t.codes[3], { code: 502, count: 6 });
  assert.equal(t.streams, 2);
  assert.equal(t.averageUs, 18400);
  assert.equal(t.p95Us, 74000);
  assert.deepEqual(t.pages[1], { app: "hello", path: "/orders/{id}", count: 41 });
  assert.deepEqual(t.visitors[0], { app: "hello", ip: "203.0.113.7", count: 64, seen: 1791633599 });
  assert.deepEqual(t.apps[1], { app: "worker", count: 27, errors: 0 });
});

test("a malformed answer is refused, never drawn as zero", async () => {
  const good = await raw();
  const bad: Record<string, unknown>[] = [
    { requests: [1, 2] }, { errors: undefined }, { requests: [...zeros().slice(1), -1] }, { errors: [...zeros().slice(1), "1"] },
    { codes: [{ code: 99, count: 1 }] }, { codes: [{ code: 1000, count: 1 }] }, { codes: null }, { other_codes: null }, { client_errors: null }, { timed: null }, { average_us: "x" }, { at_unix_ms: null },
    { pages: [{ app_id: "", path: "/", count: 1 }] }, { pages: [{ app_id: "hello", path: "no-slash", count: 1 }] }, { pages: [{ app_id: "hello", path: "/" + "a".repeat(64), count: 1 }] },
    { pages: [{ app_id: "hello", path: "/a\u202eb", count: 1 }] }, { pages: [{ app_id: "hello", path: "/a\nb", count: 1 }] },
    { visitors: [{ app_id: "hello", ip: "<b>", count: 1, seen_unix: "1" }] }, { visitors: [{ app_id: "hello", ip: "", count: 1, seen_unix: "1" }] },
    { apps: [{ app_id: 3, count: 1, errors: 0 }] }, { apps: new Array(51).fill({ app_id: "hello", count: 1, errors: 0 }) },
  ];
  for (const change of bad) assert.throws(() => parseTraffic({ ...good, ...change }), /invalid traffic/, JSON.stringify(change).slice(0, 90));
  for (const value of [null, [], "x", undefined]) assert.throws(() => parseTraffic(value), /invalid traffic/);
});

test("the summary counts the last minute", async () => {
  const s = summary(parseTraffic(await raw()));
  assert.equal(s.total, 531);
  assert.equal(s.peak, 13);
  assert.equal(s.perSecond, 531 / 60);
  assert.equal(s.serverErrors, 6);
  assert.equal(s.errorRate, (6 / 531) * 100);
  assert.equal(s.clientErrors, 11);
  assert.equal(s.averageUs, 18400);
  assert.equal(s.p95Us, 74000);
});

test("without a request there is no error rate and no answer time", () => {
  const s = summary(quiet());
  assert.deepEqual([s.total, s.perSecond, s.peak, s.errorRate, s.averageUs, s.p95Us], [0, 0, 0, null, null, null]);
  const failing = quiet({ requests: [...zeros().slice(1), 2], errors: [...zeros().slice(1), 2] });
  assert.equal(summary(failing).errorRate, 100);
});

test("no answer time is claimed unless one was measured", () => {
  // Yalnız uzun bağlantılar ya da süresi pencereden düşmüş istekler: 0 ms değil, ölçülmedi.
  const s = summary(quiet({ requests: [...zeros().slice(1), 3] }));
  assert.deepEqual([s.averageUs, s.p95Us], [null, null]);
  assert.equal(summary(quiet({ requests: [...zeros().slice(1), 3], timed: 1 })).averageUs, 0);
});

test("client errors do not depend on the shortened list of codes", () => {
  assert.equal(summary(quiet({ clientErrors: 40, codes: [{ code: 404, count: 1 }] })).clientErrors, 40);
});

test("answer codes are named by their class", () => {
  assert.deepEqual([200, 304, 404, 499, 502, 101, 600, 999].map(codeClass), ["success", "redirect", "client", "client", "server", "other", "other", "other"]);
});

test("answer times stay readable", () => {
  assert.deepEqual([400, 1_500, 18_400, 999_499, 999_600, 1_240_000, 12_400_000].map((us) => duration(us, "en")), ["0.4 ms", "1.5 ms", "18 ms", "999 ms", "1.0 s", "1.2 s", "12.4 s"]);
  assert.equal(duration(1_240_000, "tr"), "1,2 s");
});

test("failures: an old server, a sign-in and anything else are told apart", () => {
  assert.equal(trafficFailure(new Error("call failed: rpc error: code = Unimplemented desc = unknown method GetTraffic for service kadran.v1.KadranService")), "unsupported");
  assert.equal(trafficFailure('TOTP is on for this server: sign in with "kadran login"'), "signin");
  assert.equal(trafficFailure("call failed: rpc error: code = Unavailable desc = could not read traffic from the reverse proxy"), "failed");
  assert.equal(trafficFailure(undefined), "failed");
});

test("what stays on the screen after a read", async () => {
  const traffic = parseTraffic(await raw());
  const live = trafficView.read(trafficView.initial, traffic, 1_000);
  assert.deepEqual([live.state, live.traffic, live.readAt], ["live", traffic, 1_000]);
  // Kısa kesinti: sayılar okundukları anla kalır; bir dakikadan eskisi hiçbir şeyi anlatmaz.
  const brief = trafficView.fail(live, "failed", 1_000 + STALE_MS);
  assert.deepEqual([brief.state, brief.traffic, brief.readAt], ["failed", { ...traffic, visitors: [] }, 1_000]);
  assert.equal(trafficView.fail(brief, "failed", 1_001 + STALE_MS).traffic, null);
  // Oturum bitince ya da eski sunucuda adres ekranda kalmaz.
  for (const failure of ["signin", "unsupported"] as const) assert.deepEqual(trafficView.fail(live, failure, 1_001), { state: failure, traffic: null, readAt: null });
  assert.equal(trafficView.fail(trafficView.initial, "failed", 5).traffic, null);
  // Adresleri gizlemek ekrandakileri hemen siler, sayılar kalır.
  const hidden = trafficView.hide(live);
  assert.deepEqual(hidden.traffic?.visitors, []);
  assert.equal(hidden.traffic?.requests, traffic.requests);
  assert.equal(trafficView.hide(trafficView.initial), trafficView.initial);
});
