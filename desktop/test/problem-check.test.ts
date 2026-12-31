import assert from "node:assert/strict";
import { test } from "node:test";

import { bugReport, scrub } from "../src/renderer/lib/bug-report.ts";
import { FIXES, searchFixes, stepKeys } from "../src/renderer/lib/fixes.ts";
import { checkLines, type Findings } from "../src/renderer/lib/problem-check.ts";
import en from "../src/renderer/i18n/en.json" with { type: "json" };
import tr from "../src/renderer/i18n/tr.json" with { type: "json" };

const NOW = Date.parse("2026-12-31T00:00:00Z");
const day = (n: number) => new Date(NOW + n * 86_400_000).toISOString();
const text = (dict: Record<string, string>) => (key: string) => dict[key] ?? key;

const status = (over: object = {}) => ({
  daemon_version: "v0.32.1", hostname: "secret-host", daemon_uptime_seconds: "1", running_as_user: "kadran", executor_reachable: true, executor_version: "v0.32.1",
  host: { os: "Debian GNU/Linux 13", architecture: "amd64", kernel_version: "6.12.1", docker_version: "29.0", disk_total_bytes: "100", disk_available_bytes: "50" }, ...over,
}) as unknown as Findings["status"];
const live = { name: "site", domain: "site.example.com", state: "live" } as unknown as NonNullable<Findings["app"]>;
const good: Findings = { status: status(), failure: null, ms: 12, alarms: { alarms: [] } as unknown as Findings["alarms"], app: live, site: { state: "open", code: 200, durationMs: 80, points: "server", certificateExpires: day(60) } };
const levels = (found: Findings) => Object.fromEntries(checkLines(found, NOW).map(({ id, level, text: said }) => [id, `${level}:${said}`]));

test("sağlam sunucu ve site: her satır tamam", () => {
  assert.deepEqual(new Set(checkLines(good, NOW).map((l) => l.level)), new Set(["ok"]));
  assert.equal(checkLines(good, NOW).length, 8);
});

test("okunamayan hiçbir şey tamam sayılmaz", () => {
  const seen = levels({ status: null, failure: "could not connect", ms: 0, alarms: null, app: null });
  assert.deepEqual(seen, { connection: "bad:unreachable", executor: "unknown:unknown", disk: "unknown:unknown", alarms: "unknown:unknown", app: "unknown:unknown" });
  const site = levels({ ...good, site: null });
  assert.deepEqual([site.dns, site.certificate, site.site], ["unknown:unknown", "unknown:unknown", "unknown:unknown"]);
  assert.equal(levels({ ...good, status: status({ host: null }) }).disk, "unknown:unknown");
});

test("giriş isteyen sunucu ulaşılamıyor sayılmaz", () => {
  assert.equal(levels({ status: null, failure: 'sign in with "kadran login"', ms: 0, alarms: null }).connection, "warn:signin");
});

test("site sorunları ayrı satırda ve çözümüyle", () => {
  const site = (over: object) => levels({ ...good, site: { ...good.site!, ...over } });
  assert.equal(site({ state: "error", code: 502 }).site, "bad:code");
  assert.equal(site({ state: "no_answer" }).site, "bad:no_answer");
  assert.equal(site({ points: "missing" }).dns, "bad:no_record");
  assert.equal(site({ certificateExpires: day(3) }).certificate, "warn:days_left");
  assert.equal(site({ certificateExpires: day(-1) }).certificate, "bad:bad_certificate");
  assert.equal(site({ state: "certificate_problem", certificateExpires: undefined }).certificate, "bad:bad_certificate");
  const ids = new Set<string>(FIXES.map((f) => f.id));
  const problems = checkLines({ ...good, status: status({ executor_reachable: false }), app: { ...live, state: "inactive" }, site: { state: "no_answer", durationMs: 0, points: "elsewhere" } }, NOW);
  for (const line of problems) if (line.level === "bad" || line.level === "warn") assert.ok(line.fix && ids.has(line.fix), line.id);
});

test("alan adı olmayan uygulamada site satırı yok", () => {
  assert.deepEqual(Object.keys(levels({ ...good, app: { ...live, domain: "" }, site: null })), ["connection", "executor", "disk", "alarms", "app"]);
});

test("çözüm kartlarının bütün metinleri iki dilde var, fazlası yok", () => {
  const wanted = FIXES.flatMap((f) => [`fix.${f.id}.see`, `fix.${f.id}.why`, ...stepKeys(f)]).sort();
  for (const dict of [en, tr] as Record<string, string>[]) assert.deepEqual(Object.keys(dict).filter((k) => /^fix\.[a-z0-9_]+\./.test(k)).sort(), wanted);
});

test("hata metnini yazınca doğru kart bulunur", () => {
  const first = (query: string, dict: Record<string, string>) => searchFixes(query, text(dict)).map((f) => f.id);
  assert.equal(searchFixes("  ", text(en)).length, FIXES.length);
  assert.ok(first("502", tr).includes("site_502"));
  assert.ok(first("Permission denied", en).includes("ssh"));
  assert.ok(first("no space left", tr).includes("disk"));
  assert.ok(first("telefon", tr).includes("lost_phone"));
  assert.deepEqual(first("zzzz", en), []);
});

const LEAKS = ["root@203.0.113.7:2222", "203.0.113.7", "2001:db8::17", "shop.example.com", "ghp_abcdefghijklmnop", "glpat-abc123def456", "postgres://u:hunter2@db:5432/x", "SHA256:AbCdEfGh1234", "password=hunter2", "API_TOKEN: hunter2", "SECRET_THING=hunter2", "C:\\Users\\someone\\.ssh\\id", "/home/someone/.ssh/id", "hunter2hunter2hunter2hunter2hunter2", "-----BEGIN OPENSSH PRIVATE KEY----- hunter2"];

test("sır, adres ve ad biçimindeki her şey silinir", () => {
  for (const leak of LEAKS) {
    const out = scrub(`dial ${leak} failed`, []);
    assert.ok(!out.includes(leak) && !out.includes("hunter2") && !out.includes("someone"), `${leak} -> ${out}`);
  }
  assert.equal(scrub("could not reach Hetzner now", ["hetzner"]), "could not reach [name] now");
  assert.equal(scrub("connection refused", ["", "co"]), "connection refused");
  assert.equal(scrub("wrong\nthe zero\u200bwidth", []), "wrong the zero width");
});

test("özet yalnız izinli alanları taşır", () => {
  const found: Findings = { ...good, status: status({ security: { ip: "198.51.100.4" } }), alarms: { alarms: [{ kind: "disk_low", target: "secret-app", detail: "secret detail" }] } as unknown as Findings["alarms"], failure: "ssh root@203.0.113.7: secret-host refused" };
  const out = bugReport({ version: { version: "v0.32.1", commit: "abc", protocol: 1 }, found, lines: checkLines(found, NOW), known: ["secret-host", "site.example.com", "site"] });
  for (const word of ["secret", "example.com", "198.51", "203.0", "root@"]) assert.ok(!out.includes(word), `${word}:\n${out}`);
  for (const word of ["v0.32.1", "Debian GNU", "disk_low", "disk: ok (used 50)"]) assert.ok(out.includes(word), `${word}:\n${out}`);
});
