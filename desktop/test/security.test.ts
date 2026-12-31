/** Güvenlik sayfası: okunamayan ölçüm sıfır, "korunuyor" ya da "yok" görünmez (K-188). */
import assert from "node:assert/strict";
import { test } from "node:test";

import type { Profile } from "../src/renderer/bridge.ts";
import { cardOf } from "../src/renderer/lib/fleet.ts";
import { fleetSecurity, portList, securityLine, securityView } from "../src/renderer/lib/security.ts";
import type { StatusPayload } from "../src/renderer/lib/types.ts";

const profile: Profile = { name: "one", target: "root@one" };
const base: StatusPayload = { daemon_version: "v0.30.0", hostname: "one", daemon_uptime_seconds: "5", running_as_user: "kadran", executor_reachable: true, executor_version: "v0.30.0", host: null };
const card = (security?: unknown) => cardOf(profile, { status: { ...base, ...(security === undefined ? {} : { security }) } as StatusPayload });
const full = {
  report: "SECURITY_REPORT_FRESH", checked_unix: "1800000000", rejected_logins: 1610, fail2ban: "FAIL2BAN_STATE_RUNNING", banned: 1, bans: 12,
  updates: 21, security_updates: 18, reboot_required: false, lists_unix: "1799990000", ports_known: true,
  ports: [{ protocol: "tcp", number: 22 }, { protocol: "udp", number: 443 }], more_ports: 0,
};
const calm = { ...full, updates: 0, security_updates: 0 };
const view = (edit: object = {}) => securityView(card({ ...full, ...edit }));

test("tam kayıt olduğu gibi okunur", () => {
  assert.deepEqual(view(), {
    target: "root@one", name: "one", state: "ready", checked: 1_800_000_000_000, rejected: 1610, fail2ban: "running", banned: 1, bans: 12,
    updates: 21, securityUpdates: 18, reboot: false, lists: 1_799_990_000_000,
    ports: [{ protocol: "tcp", number: 22 }, { protocol: "udp", number: 443 }], morePorts: 0, closedPorts: null, tone: "warn", issues: ["updates"],
  });
});

test("durum satırı olmayan sunucu ölçüm göstermez", () => {
  assert.equal(securityView(card()).state, "old");
  assert.equal(securityView(card({ report: "SECURITY_REPORT_MISSING" })).state, "missing");
  for (const bad of [null, 7, [], {}, { ...full, report: "SECURITY_REPORT_STALE" }, { ...full, report: "SECURITY_REPORT_UNREADABLE" }, { ...full, report: "NEW" }]) {
    const v = securityView(card(bad));
    assert.equal(v.state, "unknown", JSON.stringify(bad));
    assert.deepEqual([v.rejected, v.updates, v.ports, v.fail2ban, v.tone], [null, null, null, "unknown", "muted"]);
  }
  assert.equal(securityView(cardOf(profile, {})).state, "loading");
  assert.equal(securityView(cardOf(profile, { failure: "ssh: connect to host down port 22" })).state, "unreachable");
});

test("okunamayan sayı sıfır olmaz", () => {
  for (const bad of [undefined, null, -1, 1.5, "x", Number.NaN]) {
    const v = view({ rejected_logins: bad, updates: bad, security_updates: bad, banned: bad, bans: bad });
    assert.deepEqual([v.rejected, v.updates, v.securityUpdates, v.banned, v.bans], [null, null, null, null, null], String(bad));
  }
  assert.equal(view({ ports_known: false, ports: [] }).ports, null);
  assert.deepEqual(view({ ports: [] }).ports, []);
  assert.equal(view({ ports: "x" }).ports, null);
  // Tanınmayan bir satır listenin tamamını şüpheli yapar: eksik liste "hepsi bu" diye gösterilmez.
  assert.equal(view({ ports: [{ protocol: "tcp", number: 22 }, { protocol: "tcp", number: 0 }] }).ports, null);
  assert.equal(view({ lists_unix: undefined }).lists, null);
  assert.equal(view({ checked_unix: "9e99" }).checked, null);
});

test("fail2ban yalnız kanıtla engelliyor görünür", () => {
  const state = (s: unknown) => view({ fail2ban: s }).fail2ban;
  assert.deepEqual(["NOT_INSTALLED", "STOPPED", "RUNNING", "BROKEN", "UNSPECIFIED", "NEW"].map((s) => state(`FAIL2BAN_STATE_${s}`)), ["none", "stopped", "running", "broken", "unknown", "unknown"]);
  assert.equal(state(undefined), "unknown");
});

test("özet: sorun varsa uyarı, engellemeyen fail2ban kırmızı, okunamayan ölçüm yeşil sayılmaz", () => {
  const sum = (edit: object) => { const { tone, issues } = securityView(card({ ...calm, ...edit })); return [tone, ...issues]; };
  assert.deepEqual(sum({}), ["ok"]);
  assert.deepEqual(sum({ updates: 3 }), ["ok"]);
  assert.deepEqual(sum({ security_updates: 1, updates: 1 }), ["warn", "updates"]);
  assert.deepEqual(sum({ reboot_required: true }), ["warn", "reboot"]);
  assert.deepEqual(sum({ fail2ban: "FAIL2BAN_STATE_NOT_INSTALLED" }), ["warn", "fail2ban"]);
  assert.deepEqual(sum({ fail2ban: "FAIL2BAN_STATE_STOPPED", security_updates: 2 }), ["warn", "fail2ban", "updates"]);
  assert.deepEqual(sum({ fail2ban: "FAIL2BAN_STATE_BROKEN" }), ["bad", "fail2ban"]);
  assert.deepEqual(sum({ fail2ban: "FAIL2BAN_STATE_NEW" }), ["muted"]);
  assert.deepEqual(sum({ security_updates: undefined }), ["muted"]);
  assert.deepEqual(sum({ rejected_logins: undefined }), ["muted"]);
  assert.deepEqual(sum({ ports_known: false }), ["muted"]);
  for (const key of ["banned", "bans", "updates", "checked_unix"]) assert.deepEqual(sum({ [key]: undefined }), ["muted"], key);
  // Çalışmayan fail2ban'ın yasak sayısı yoktur; söylenirse de sayılmaz.
  assert.equal(view({ fail2ban: "FAIL2BAN_STATE_BROKEN", banned: 4 }).banned, null);
});

test("filo toplamı eksik sunucuyu söyler", () => {
  const two = [view(), view({ rejected_logins: 90, banned: 2, security_updates: 0, updates: 0 })];
  const whole = (value: number | null) => ({ value, complete: true });
  const part = (value: number | null) => ({ value, complete: false });
  assert.deepEqual(fleetSecurity(two), { rejected: whole(1700), banned: whole(3), securityUpdates: whole(18), blocking: whole(2), checked: 2, partial: false });
  assert.deepEqual(fleetSecurity([...two, securityView(card())]), { rejected: part(1700), banned: part(3), securityUpdates: part(18), blocking: part(2), checked: 2, partial: true });
  // Eksik olan yalnız ilgili toplamı eksik yapar.
  const noUpdates = fleetSecurity([view(), view({ security_updates: undefined, updates: undefined })]);
  assert.deepEqual([noUpdates.securityUpdates, noUpdates.rejected, noUpdates.partial], [part(18), whole(3220), true]);
  // Hiçbiri okunamadıysa toplam sıfır değil, yok.
  assert.deepEqual(fleetSecurity([securityView(card())]), { rejected: part(null), banned: part(null), securityUpdates: part(null), blocking: part(null), checked: 0, partial: true });
  // fail2ban'ı olmayan sunucuda yasak sayısı yoktur; bu bir eksik okuma değildir.
  assert.equal(fleetSecurity([view({ fail2ban: "FAIL2BAN_STATE_NOT_INSTALLED", banned: undefined, bans: undefined })]).partial, false);
});

test("düğmelerin yazdığı komutlar", () => {
  assert.deepEqual(Object.values(securityLine), ["security bans", "security unban ", "security fail2ban", "security updates", "security updates -install", "security close ", "security open ", "vault save", "vault save -again"]);
});

test("kapatılan port: kaydın anı yoksa bilinmiyor, dinleyicisi görünmese de listede", () => {
  const tcp = (number: number) => ({ protocol: "tcp" as const, number });
  const closed = { closed_checked_unix: "1800000000", closed_ports: [tcp(3306)] };
  assert.deepEqual(view(closed).closedPorts, [tcp(3306)]);
  for (const report of ["SECURITY_REPORT_STALE", "SECURITY_REPORT_MISSING"]) {
    const stale = view({ ...closed, report });
    assert.equal(stale.ports, null);
    assert.deepEqual(portList(stale).others, [{ ...tcp(3306), closed: true }]);
  }
  assert.deepEqual(view({ ...closed, closed_ports: [] }).closedPorts, []);
  for (const bad of [{ closed_ports: [tcp(3306)] }, { closed_checked_unix: "1800000000" }, { ...closed, closed_ports: [tcp(3306), tcp(0)] }]) {
    assert.equal(view(bad).closedPorts, null);
  }
  const listed = portList(view({ ...closed, ports: [tcp(22), tcp(443), tcp(8080)] }));
  assert.deepEqual(listed.basic, [tcp(22), tcp(443)]);
  assert.deepEqual(listed.others, [{ ...tcp(3306), closed: true }, { ...tcp(8080), closed: false }]);
  // Kapatılan web portu açılabilir; SSH ve web portuna kapatma düğmesi çıkmaz.
  assert.deepEqual(portList({ ports: [tcp(80)], closedPorts: [tcp(80)] }), { basic: [], others: [{ ...tcp(80), closed: true }] });
  assert.deepEqual(portList(view({ ports: [tcp(8080)] })).others, [{ ...tcp(8080), closed: null }]);
  assert.deepEqual(portList({ ports: null, closedPorts: null }), { basic: [], others: [] });
});
