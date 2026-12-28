import assert from "node:assert/strict";
import { test } from "node:test";

import type { Row, SiteResult } from "../src/renderer/lib/applications.ts";
import { alarmTile, attention, byDay, certificate, deploymentsOf, deploysTile, serversTile, sitesTile, siteSummary, stillChecking, type Deployment } from "../src/renderer/lib/overview.ts";
import { cardOf } from "../src/renderer/lib/fleet.ts";

const NOW = Date.parse("2026-12-28T12:00:00Z");
const profile = { name: "hetzner", target: "root@one", provider: "hetzner" };
const site = (over: Partial<Row>): Row => ({
  key: over.name ?? "web", place: "server:root@one", label: "hetzner", name: "web", domain: "web.org", state: "live", profile, checkable: true,
  last: { time: "2026-12-27T12:00:00Z", state: "built", commit: "abc1234" }, ...over,
});
const open: SiteResult = { state: "open", durationMs: 40 };
const down: SiteResult = { state: "no_answer", durationMs: 5000 };

test("the site count separates working, broken and unknown", () => {
  const rows = [site({}), site({ name: "api" }), site({ name: "old", seen: "2026-12-26T00:00:00Z" }), site({ name: "bot", state: "never", last: undefined, domain: "" })];
  assert.deepEqual(siteSummary(rows, new Map([["web", open], ["api", down]])), { total: 4, ok: 1, problems: 1, unknown: 2 });
  assert.deepEqual(siteSummary([], new Map()), { total: 0, ok: 0, problems: 0, unknown: 0 });
});

test("a certificate is fine until renewal is overdue, bad once it ended", () => {
  const at = (days: number) => certificate(new Date(NOW + days * 86_400_000).toISOString(), NOW);
  assert.deepEqual(at(60), { days: 60, tone: "ok" });
  assert.deepEqual(at(14), { days: 14, tone: "ok" });
  assert.deepEqual(at(13.5), { days: 13, tone: "warn" });
  assert.deepEqual(at(-0.5), { days: -1, tone: "bad" });
  assert.equal(certificate(undefined, NOW), null);
  assert.equal(certificate("nonsense", NOW), null);
});

test("deployments come newest first, an app without one is left out", () => {
  const rows = [site({}), site({ name: "api", last: { time: "2026-12-28T11:00:00Z", state: "failed", commit: "" } }), site({ name: "new", last: undefined })];
  assert.deepEqual(deploymentsOf(rows).map((d) => d.row.name), ["api", "web"]);
});

test("deployments are grouped by calendar day of this computer", () => {
  const one = (time: string): Deployment => ({ row: site({}), release: { time, state: "built", commit: "" } });
  const local = (day: number, hour: number) => new Date(2026, 11, day, hour).toISOString();
  const groups = byDay([one(local(28, 9)), one(local(28, 1)), one(local(27, 23))]);
  assert.deepEqual(groups.map((g) => g.items.length), [2, 1]);
  assert.equal(new Date(groups[0]!.day).getDate(), 28);
});

test("attention lists what needs a hand, worst first, and says where to go", () => {
  const rows = [
    site({}), site({ name: "api" }), site({ name: "shop", last: { time: "2026-12-28T11:00:00Z", state: "failed", commit: "" } }),
    site({ name: "blog", domain: "blog.org" }), site({ name: "lost", domain: "lost.org" }),
  ];
  const checks = new Map<string, SiteResult>([
    ["web", open], ["api", down], ["shop", open],
    ["blog", { ...open, certificateExpires: new Date(NOW + 5 * 86_400_000).toISOString() }], ["lost", { ...down, points: "missing" }],
  ]);
  const alarm = { id: "a", kind: "disk_full", target: "host", severity: "ALARM_SEVERITY_WARNING", since_unix: 1, detail: "" };
  const cards = [
    cardOf(profile, { status: { host: {}, executor_reachable: true, running_as_user: "kadrand" } as never, alarms: { alarms: [alarm], delivery_is_local_only: false } }),
    cardOf({ name: "gcp", target: "root@two" }, { failure: "this server asks for a code: run kadran login" }),
  ];
  const items = attention({ rows, checks, cards, offline: false, now: NOW });
  const said = items.map((i) => `${i.tone} ${i.text} ${i.params.name ?? ""}`.trim());
  assert.deepEqual(said, [
    "bad attention.no_answer api", "bad attention.dns_missing lost",
    "warn attention.deploy_failed shop", "warn attention.certificate_soon blog", "warn attention.alarm hetzner", "warn attention.login gcp",
  ]);
  assert.deepEqual(items[0]!.go, { to: "app", key: "api" });
  assert.deepEqual(items[4]!.go, { to: "server", target: "root@one", view: "alarms" });
  assert.deepEqual(items[5]!.go, { to: "login", name: "gcp" });
  assert.equal(new Set(items.map((i) => i.key)).size, items.length);
});

test("an offline computer is one line, not every site broken", () => {
  const items = attention({ rows: [site({}), site({ name: "api" })], checks: new Map([["web", down], ["api", down]]), cards: [], offline: true, now: NOW });
  assert.deepEqual(items.map((i) => i.text), ["attention.offline"]);
});

const status = { host: {}, executor_reachable: true, running_as_user: "kadrand" } as never;
const alarmList = (...severities: string[]) => ({ alarms: severities.map((severity, i) => ({ id: String(i), kind: "disk_low", target: "host", severity, since_unix: "1", detail: "" })), delivery_is_local_only: true });

test("no alarms is only said when every server's list was read", () => {
  const read = cardOf(profile, { status, alarms: alarmList() });
  const unread = cardOf({ name: "gcp", target: "root@two" }, { status, alarmsFailure: "internal error" });
  const waiting = cardOf({ name: "new", target: "root@three" }, {});
  assert.deepEqual(alarmTile([read]), { value: "0", note: "overview.alarms_none", tone: "ok", count: 0 });
  assert.deepEqual(alarmTile([read, unread]), { value: "—", note: "overview.alarms_unread", tone: "muted", count: 1 });
  assert.deepEqual(alarmTile([unread, waiting]), { value: "…", note: "resource.loading", tone: "muted", count: 0 });
  // Bilinen bir alarm, okunamayan sunucu yüzünden gizlenmez.
  assert.deepEqual(alarmTile([unread, cardOf(profile, { status, alarms: alarmList("ALARM_SEVERITY_WARNING") })]), { value: "1", note: "overview.alarms_open", tone: "warn", count: 1 });
  assert.equal(alarmTile([cardOf(profile, { status, alarms: alarmList("ALARM_SEVERITY_WARNING", "ALARM_SEVERITY_CRITICAL") })]).tone, "bad");
});

test("the site tile never calls unread places fine", () => {
  const all = { total: 3, ok: 3, problems: 0, unknown: 0 };
  const none = { total: 0, ok: 0, problems: 0, unknown: 0 };
  assert.deepEqual(sitesTile(all, false, 0), { value: "3 / 3", note: "overview.sites_ok", tone: "ok", count: 0 });
  assert.deepEqual(sitesTile(all, false, 2), { value: "3 / 3", note: "overview.sites_unread", tone: "muted", count: 2 });
  assert.deepEqual(sitesTile(all, true, 0), { value: "3 / 3", note: "resource.loading", tone: "muted", count: 0 });
  assert.deepEqual(sitesTile(none, true, 0), { value: "…", note: "resource.loading", tone: "muted", count: 0 });
  assert.deepEqual(sitesTile(none, false, 1), { value: "—", note: "overview.sites_unread", tone: "muted", count: 1 });
  assert.deepEqual(sitesTile(none, false, 0), { value: "0", note: "overview.sites_none", tone: "muted", count: 0 });
  assert.deepEqual(sitesTile({ total: 3, ok: 1, problems: 1, unknown: 1 }, true, 2), { value: "1 / 3", note: "overview.sites_problem", tone: "warn", count: 1 });
  assert.deepEqual(sitesTile({ total: 3, ok: 1, problems: 0, unknown: 2 }, false, 2), { value: "1 / 3", note: "overview.sites_unknown", tone: "ok", count: 2 });
});

test("servers still being read are not called reachable", () => {
  const ready = cardOf(profile, { status, alarms: alarmList() });
  const waiting = cardOf({ name: "new", target: "root@three" }, {});
  const locked = cardOf({ name: "gcp", target: "root@two" }, { failure: "sign in with \"kadran login\"" });
  const down = cardOf({ name: "old", target: "root@four" }, { failure: "timeout" });
  assert.deepEqual([locked.state, down.state], ["totp", "unreachable"]);
  assert.deepEqual(serversTile([ready]), { value: "1 / 1", note: "overview.servers_ok", tone: "ok", count: 0 });
  assert.deepEqual(serversTile([ready, waiting]), { value: "1 / 2", note: "resource.loading", tone: "muted", count: 0 });
  assert.deepEqual(serversTile([ready, waiting, locked]), { value: "1 / 3", note: "fleet.sum_sign_in", tone: "warn", count: 1 });
  assert.deepEqual(serversTile([ready, locked, down]), { value: "1 / 3", note: "fleet.sum_failed", tone: "bad", count: 1 });
  assert.deepEqual(serversTile([]), { value: "0", note: "overview.servers_none", tone: "muted", count: 0 });
});

test("an unreadable alarm list needs a look; alarms of a half-readable server stay", () => {
  const needs = (data: Parameters<typeof cardOf>[1]) => attention({ rows: [], checks: new Map(), cards: [cardOf(profile, data)], offline: false, now: NOW }).map((x) => x.text);
  assert.deepEqual(needs({ status, alarmsFailure: "internal error" }), ["attention.alarms_unread"]);
  assert.deepEqual(needs({ failure: "timeout", alarms: alarmList("ALARM_SEVERITY_WARNING") }), ["attention.unreachable", "attention.alarm"]);
  assert.deepEqual(needs({ status, alarms: alarmList() }), []);
});

test("nothing is called fine before the first reads end", () => {
  const ready = cardOf(profile, { status, alarms: alarmList() });
  assert.equal(stillChecking(false, [ready, cardOf({ name: "new", target: "root@three" }, {})], [], new Map(), true), true);
  assert.equal(stillChecking(false, [ready], [site({})], new Map(), false), true);
  assert.equal(stillChecking(false, [ready], [site({})], new Map([["web", open]]), false), false);
  assert.equal(stillChecking(false, [ready], [site({})], new Map(), true), false);
  assert.equal(stillChecking(false, [ready], [site({ checkable: false })], new Map(), false), false);
  assert.equal(stillChecking(true, [ready], [site({})], new Map([["web", open]]), true), true);
});

test("the deployment tile never says zero or none for a place it could not read", () => {
  const tile = (week: number, failed: number, last: string | undefined, pending: boolean, blind: number) => deploysTile({ week, failed, last }, pending, blind);
  assert.deepEqual(tile(0, 0, undefined, true, 0), { value: "…", note: "resource.loading", tone: "muted", count: 0 });
  assert.deepEqual(tile(0, 0, undefined, false, 1), { value: "—", note: "overview.sites_unread", tone: "muted", count: 1 });
  assert.deepEqual(tile(0, 0, undefined, false, 0), { value: "0", note: "overview.deploys_none", tone: "muted", count: 0 });
  assert.deepEqual(tile(0, 0, "x", false, 1), { value: "—", note: "overview.sites_unread", tone: "muted", count: 1 });
  assert.deepEqual(tile(0, 0, "x", true, 0), { value: "…", note: "resource.loading", tone: "muted", count: 0 });
  assert.deepEqual(tile(3, 0, "x", false, 2), { value: "3", note: "overview.sites_unread", tone: "muted", count: 2 });
  assert.deepEqual(tile(3, 1, "x", false, 2), { value: "3", note: "overview.deploys_failed", tone: "warn", count: 1 });
  assert.equal(tile(3, 0, "x", false, 0).note, "overview.deploys_last");
  assert.equal(tile(0, 0, "x", false, 0).note, "overview.deploys_idle");
});
