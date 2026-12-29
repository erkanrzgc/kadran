import test from "node:test";
import assert from "node:assert/strict";
import * as api from "../src/renderer/lib/applications.ts";
import { createRequestScope } from "../src/renderer/lib/management.ts";
import { Operations } from "../src/renderer/lib/operations.ts";

const profile = { target: "one", name: "First" };
const seen = "2026-12-27T12:00:00Z";
const live = { time: seen, state: "built", commit: "abcdef0" };
const last = { time: seen, state: "failed", commit: "abcdef1" };
const app = { name: "web", domain: "a.example.org", repository: "site", branch: "main", replicas: 2, releaseCount: 2, last };
const overview = { ...app, state: "live", live };
const saved = { apps: { seen, rows: [app, { ...app, name: "gone" }] } };
const down = { state: "no_answer", durationMs: 5000 };
const open = { state: "open", durationMs: 32, code: 200 };

test("same name on separate servers has separate keys, live and last are independent", () => {
  assert.equal(typeof api.serverRows, "function");
  const [a] = api.serverRows(profile, [overview], saved);
  const [b] = api.serverRows({ ...profile, target: "two" }, [overview], {});
  assert.notEqual(a.key, b.key);
  assert.equal(a.live.commit, live.commit);
  assert.equal(a.last.commit, last.commit);
  assert.equal(a.seen, undefined);
  assert.equal(api.serverRows(profile, [], saved).length, 0);
});

test("partial reads use only matching stored rows, no invented live release or domain", () => {
  const rows = api.serverRows(profile, [{ name: "web", state: "failed" }, { name: "new", state: "failed" }], saved);
  assert.equal(rows.length, 2);
  assert.equal(rows[0].seen, seen);
  assert.equal(rows[0].live, undefined);
  assert.equal(rows[0].last.commit, last.commit);
  assert.equal(rows[0].checkable, false);
  assert.equal(rows[1].state, "failed");
  assert.equal(rows[1].domain, "");
  const [old] = api.serverRows(profile, null, saved);
  assert.equal(old.checkable, true);
  assert.equal(old.state, "stored");
  assert.equal(api.serverRows(profile, null, {}).length, 0);
});

test("mixed list sorts trouble first then name and filters by place and address", () => {
  const [web, beta] = api.serverRows(profile, [overview, { ...overview, name: "beta", last: live }], {});
  const [alpha] = api.vercelRows([{ name: "alpha", address: "x.org", production: null }]);
  const [z, twin] = api.railwayRows(["a", "b"].map(key => ({ key, name: "z", project: "p", environment: "prod",
    address: "", state: "SUCCESS", stopped: key === "a", deployedAt: 1 })));
  assert.notEqual(z.key, twin.key);
  const rows = [alpha, beta, z, web];
  const checks = new Map([[beta.key, down]]);
  // Çalışmayanlar (beta yanıt vermiyor, z durdurulmuş), sonra yalnız dağıtımı düşen web.
  assert.deepEqual(api.visibleRows(rows, checks, "", ""), [beta, z, web, alpha]);
  assert.deepEqual(api.visibleRows(rows, checks, " X.ORG ", "vercel"), [alpha]);
  assert.deepEqual(api.visibleRows(rows, checks, "web", "railway"), []);
});

test("a site keeps its last answer until its address changes or it leaves the list", () => {
  const site = { key: "web", target: "one", name: "web", domain: "a.org" };
  const checked = new Map([["web", { domain: "a.org", result: open }], ["gone", { domain: "b.org", result: down }]]);
  assert.deepEqual([...api.knownChecks([site], checked)], [["web", open]]);
  assert.deepEqual([...api.knownChecks([{ ...site, domain: "new.org" }], checked)], []);
});

test("offline warning needs checked sites and only no-answer results", () => {
  assert.equal(api.offline([]), false);
  assert.equal(api.offline([down, down]), true);
  assert.equal(api.offline([down, open]), false);
  assert.equal(api.offline([down, { ...down, state: "certificate_problem" }]), false);
});

test("stored database timestamps survive a failed engine, never resurrect an absent one", () => {
  const saved = { databases: { seen, rows: [
    { id: "web", engine: "db", state: "running" },
    { id: "web", engine: "redis", state: "stopped" },
  ] } };
  const links = api.linksFor([{ id: "web", db: { state: "absent" }, redis: { state: "failed" } }], saved);
  assert.deepEqual(links, [{ id: "web", engine: "redis", state: "stopped", seen }]);
  assert.deepEqual(api.linksFor([], saved), []);
  assert.equal(api.linksFor(null, saved).length, 2);
});

test("a rejected check is not a no-answer result and does not drop other sites", async () => {
  const rows = [{ key: "one" }, { key: "two" }];
  const results = await api.checkRound(rows, new Set(), () => true, async row => {
    if (row.key === "one") throw new Error("invalid app domain");
    return open;
  });
  assert.deepEqual([...results], [["two", open]]);
});

test("an unreadable row and a failed last deployment keep separate states", () => {
  const [unread, built] = api.serverRows(profile, [{ ...overview, state: "failed" }, overview], {});
  assert.equal(unread.state, "failed");
  assert.equal(unread.last, undefined);
  assert.equal(api.tone(built, open), "warn", "the site is up, only the last deployment failed");
  assert.equal(api.tone(built, down), "bad", "a site that does not answer is worse than a failed deployment");
  assert.equal(api.tone(unread), "muted", "unreadable is not broken");
  assert.equal(api.tone({ ...built, last: built.live }, open), "ok");
  assert.equal(api.tone({ ...built, last: built.live }, { ...open, state: "responds", code: 401 }), "warn");
  assert.equal(api.tone({ ...built, locked: true }), "muted", "an ended sign-in says nothing about the site");
  // Site bu bilgisayardan ölçülür: oturum bitmiş olsa da yanıtı günceldir.
  assert.equal(api.tone({ ...built, locked: true }, { state: "open", durationMs: 9 }), "ok", "a signed-out server's site answered just now");
  assert.equal(api.tone({ ...built, seen: "2026-12-27T12:00:00Z" }, { state: "responds", code: 404, durationMs: 9 }), "warn", "an unexpected answer is worth a look");
});

test("superseded and removed server replies are ignored independently", async () => {
  const batch = api.serverBatch();
  const first = Promise.withResolvers<string>();
  const removed = Promise.withResolvers<string>();
  const seen: string[] = [];
  const publish = (value: string) => seen.push(value);
  const old = batch.read("one", () => first.promise, publish);
  const late = batch.read("two", () => removed.promise, publish);
  await batch.read("one", async () => "new", publish);
  assert.deepEqual(batch.waiting(), ["two"]);
  first.resolve("old");
  await old;
  batch.stop();
  removed.resolve("removed");
  await late;
  assert.deepEqual(seen, ["new"]);
});

test("the operations store identifies which same-name application needs refreshing", async () => {
  const store = new Operations();
  const keys: string[] = [];
  store.listeners.add((notice, key) => { if (notice && key) keys.push(key); });
  await store.start("one/web", "web", async () => "sites.deployed");
  await store.start("two/web", "web", async () => "sites.deployed");
  assert.deepEqual(keys, ["one/web", "two/web"]);
});

test("checks run visible rows first, max eight; hiding cancels the queue and stale results", async () => {
  const rows = Array.from({ length: 19 }, (_, i) => ({ key: String(i) }));
  const calls: string[] = [];
  let visible = true;
  const results = await api.checkRound(rows, new Set(["18"]), () => visible, async (row: {key:string}) => {
    calls.push(row.key);
    await Promise.resolve();
    visible = false;
    return open;
  });
  assert.equal(calls[0], "18");
  assert.equal(calls.length, 8);
  assert.equal(results.size, 0);
  await api.checkRound(rows, new Set(), () => false, () => calls.push("hidden"));
  assert.equal(calls.length, 8);
});

test("the visible site's answer is available while a slower site is still pending", async () => {
  const slow = Promise.withResolvers<typeof open>();
  const shown: string[] = [];
  const result = api.checkRound([{ key: "fast" }, { key: "slow" }], new Set(["fast"]), () => true,
    row => row.key === "fast" ? Promise.resolve(open) : slow.promise, key => shown.push(key));
  await new Promise(resolve => setImmediate(resolve));
  slow.resolve(open);
  assert.deepEqual(shown, ["fast"]);
  await result;
  assert.deepEqual(shown, ["fast", "slow"]);
});

test("late round after removal never publishes, next waits for in-flight work", async () => {
  const queue = api.siteQueue();
  const finish = Promise.withResolvers<void>();
  const calls: string[] = [];
  let current = true;
  const old = queue(() => current, async () => { calls.push("old"); await finish.promise; return 1; });
  await Promise.resolve();
  current = false;
  const next = queue(() => true, async () => { calls.push("new"); return 2; });
  assert.deepEqual(calls, ["old"]);
  finish.resolve();
  assert.equal(await old, undefined);
  assert.equal(await next, 2);
  assert.deepEqual(calls, ["old", "new"]);
});

test("late history for the previous selection is discarded", async () => {
  const query = createRequestScope();
  const old = Promise.withResolvers<string>();
  const result = query.run(() => old.promise);
  query.invalidate();
  const next = await query.run(async () => "two");
  old.resolve("one");
  assert.deepEqual(await result, { status: "discarded" });
  assert.equal(next.status, "success");
});

test("a confirmation is valid only for what it was asked about", () => {
  const [row] = api.serverRows(profile, [overview], {});
  const basis = (change: object, action: "deploy" | "rollback") => api.operationBasis({ ...row, ...change }, action);
  assert.equal(basis({ last: live }, "deploy"), basis({}, "deploy"));
  assert.equal(basis({ last: live }, "rollback"), basis({}, "rollback"));
  assert.notEqual(basis({ app: { ...app, branch: "release" } }, "deploy"), basis({}, "deploy"));
  assert.notEqual(basis({ app: { ...app, repository: "other" } }, "deploy"), basis({}, "deploy"));
  assert.notEqual(basis({ live: last }, "rollback"), basis({}, "rollback"));
  assert.equal(typeof basis({ state: "outside_history", live: undefined }, "rollback"), "string");
  assert.equal(typeof basis({ state: "never" }, "deploy"), "string");
  for (const state of ["never", "inactive"]) assert.equal(basis({ state }, "rollback"), null, state);
  for (const change of [{ state: "failed" }, { seen }, { locked: true }, { app: undefined }])
    for (const action of ["deploy", "rollback"] as const) assert.equal(basis(change, action), null, JSON.stringify(change));
});

test("a platform counts as read only after its own answer", () => {
  const list = { projects: [] };
  const waiting = { data: null, error: null };
  assert.equal(api.lastRead(null, false, { data: list, error: null }), null);
  assert.equal(api.lastRead(list, true, waiting), list);
  assert.equal(api.lastRead(list, true, { data: null, error: "down" }), null);
  assert.equal(api.lastRead(list, false, waiting), null);
  assert.equal(api.lastRead(null, true, { data: list, error: null }), list);

  const servers = new Set(["one"]);
  const read = { installed: true, loading: false, last: list };
  assert.equal(api.hasUnread(["one"], servers, [read, { installed: false, loading: false, last: null }]), false);
  assert.equal(api.hasUnread(["one", "two"], servers, [read]), true);
  assert.equal(api.hasUnread(["one"], servers, [read, { installed: null, loading: false, last: null }]), true);
  assert.equal(api.hasUnread(["one"], servers, [{ ...read, loading: true, last: null }]), true);
  assert.equal(api.hasUnread(["one"], servers, [{ ...read, loading: true }]), false);
  assert.equal(api.hasUnread(["one"], servers, [{ ...read, last: null }]), false);
});

test("uyuyabilen uygulamaya denetim istek atmaz: istek onu uyanık tutar", () => {
  const [plain] = api.serverRows(profile, [overview], {});
  const [asleep] = api.serverRows(profile, [{ ...overview, sleepAfter: 30, asleep: true }], {});
  const [stored] = api.serverRows(profile, null, { apps: { seen, rows: [{ ...app, sleepAfter: 30 }] } });
  assert.deepEqual([plain, asleep, stored].map(api.watched), [true, false, false]);
  assert.equal(asleep.checkable, true, "site elle açılabilir");
  assert.equal(api.tone(asleep), "muted");
  assert.equal(api.siteNote(asleep, true, "x"), "sites.asleep");
  assert.equal(api.siteNote(stored, true, "x"), "sites.sleeps");
  assert.equal(api.siteNote(plain, false, "x"), "sites.checking");
  assert.equal(api.siteNote(plain, true, "x"), "x");
});
