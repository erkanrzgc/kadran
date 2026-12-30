/** Integrations: kanal ve GitHub satırları; bilinmeyen durum ne "bağlı" ne "kapalı" görünür (K-185). */
import assert from "node:assert/strict";
import { test } from "node:test";

import type { Profile } from "../src/renderer/bridge.ts";
import { cardOf } from "../src/renderer/lib/fleet.ts";
import { parseGitHubConnection } from "../src/renderer/lib/github.ts";
import { parseGitLabConnection } from "../src/renderer/lib/gitlab.ts";
import { channelActions, channelRow, githubRow, gitlabActions, gitlabRow, notifyLine, readNotify } from "../src/renderer/lib/integrations.ts";
import type { StatusPayload } from "../src/renderer/lib/types.ts";

const profile: Profile = { name: "one", target: "root@one" };
const base: StatusPayload = { daemon_version: "v0.29.0", hostname: "one", daemon_uptime_seconds: "5", running_as_user: "kadran", executor_reachable: true, executor_version: "v0.29.0", host: null };
const card = (notify?: unknown) => cardOf(profile, { status: { ...base, ...(notify === undefined ? {} : { notify }) } as StatusPayload });
const fresh = (...channels: unknown[]) => ({ report: "NOTIFY_REPORT_FRESH", checked_unix: "1800000000", channels });
const telegram = (state: string, last = "0") => ({ name: "telegram", state, last_sent_unix: last });

test("çalışan kanal son gönderimiyle, listede olmayan kanal bağlı değil", () => {
  const c = card(fresh(telegram("NOTIFY_STATE_OK", "1800000000")));
  assert.deepEqual(channelRow(c, "telegram"), { target: "root@one", name: "one", state: "ok", text: "integrations.ok", tone: "ok", lastSent: 1_800_000_000_000 });
  assert.deepEqual(channelRow(c, "gmail"), { target: "root@one", name: "one", state: "off", text: "integrations.off", tone: "muted", lastSent: null });
  assert.equal(channelRow(card(fresh(telegram("NOTIFY_STATE_OK"))), "telegram").lastSent, null);
});

test("her başarısızlığın kendi nedeni var", () => {
  const text = (state: string) => channelRow(card(fresh(telegram(state))), "telegram");
  assert.deepEqual(["CONFIG", "AUTH", "NETWORK", "OTHER"].map((s) => text(`NOTIFY_STATE_${s}`).text), ["integrations.config", "integrations.auth", "integrations.network", "integrations.other"]);
  assert.equal(text("NOTIFY_STATE_AUTH").state, "failed");
  assert.equal(text("NOTIFY_STATE_AUTH").tone, "bad");
});

test("bilinmeyen durum bağlı ya da kapalı denmez", () => {
  const state = (notify?: unknown) => channelRow(card(notify), "telegram").state;
  assert.equal(state(), "old");
  assert.equal(state({ report: "NOTIFY_REPORT_MISSING", channels: [] }), "missing");
  for (const bad of [
    { report: "NOTIFY_REPORT_STALE", channels: [telegram("NOTIFY_STATE_OK")] },
    { report: "NOTIFY_REPORT_UNREADABLE", channels: [] },
    { report: "NOTIFY_REPORT_NEW", channels: [telegram("NOTIFY_STATE_OK")] },
    { report: "NOTIFY_REPORT_FRESH" },
    fresh(),
    fresh(telegram("NOTIFY_STATE_NEW")),
    fresh(telegram("NOTIFY_STATE_UNSPECIFIED")),
    fresh({ name: "telegram" }),
    fresh(null),
    null, 7, "x", [],
  ]) assert.equal(state(bad), "unknown", JSON.stringify(bad));
});

test("ulaşılamayan ve giriş isteyen sunucu", () => {
  const failed = (failure: string) => channelRow(cardOf(profile, { failure }), "gmail").state;
  assert.equal(failed("run kadran login first"), "totp");
  assert.equal(failed("connection refused"), "unreachable");
  assert.equal(channelRow(cardOf(profile, {}), "gmail").state, "loading");
});

test("readNotify adı tanımadığı kanalı atar", () => {
  const read = readNotify(fresh({ name: "pager", state: "NOTIFY_STATE_OK", last_sent_unix: "1" }, telegram("NOTIFY_STATE_OK")));
  assert.deepEqual(read?.kind === "fresh" ? [...read.channels.keys()] : null, ["telegram"]);
});

test("GitHub satırları", () => {
  const row = (state: string, more = {}) => githubRow(profile, { connection: parseGitHubConnection({ connection: { state, ...more } }), error: null });
  assert.deepEqual(row("STATE_CONNECTED", { login: "octo" }), { target: "root@one", name: "one", state: "ok", text: "integrations.ok", tone: "ok", login: "octo" });
  assert.equal(row("STATE_NOT_CONNECTED").state, "off");
  assert.equal(row("STATE_NOT_CONNECTED", { reconnect_required: true }).text, "integrations.github_refused");
  assert.equal(row("STATE_PENDING").text, "integrations.pending");
  assert.equal(row("STATE_FAILED", { failure: "GIT_HUB_FAILURE_NETWORK" }).text, "github.failure_network");
  const failed = (message: string) => githubRow(profile, { connection: null, error: message });
  assert.equal(failed("rpc error: code = Unimplemented desc = x").state, "old");
  assert.equal(failed("run kadran login first").state, "totp");
  assert.equal(failed("connection refused").state, "unreachable");
});

test("GitLab satırı: bitiş günü, reddedilen anahtar ve bozuk yanıt", () => {
  const row = (connection: unknown) => gitlabRow(profile, parseGitLabConnection({ connection }), null);
  assert.deepEqual(row({ connected: true, expires_at: "2027-03-01T00:00:00Z" }), { target: "root@one", name: "one", state: "ok", text: "integrations.ok", tone: "ok", expires: "2027-03-01" });
  assert.equal(row({ connected: true, expires_at: null }).expires, "");
  assert.equal(row({ connected: false }).state, "off");
  assert.equal(row({ connected: true, reconnect_required: true }).text, "integrations.gitlab_refused");
  for (const bad of [undefined, null, [], { connected: "true" }]) assert.throws(() => parseGitLabConnection({ connection: bad }));
  assert.equal(gitlabRow(profile, null, "rpc error: code = Unimplemented desc = x").state, "old");
  assert.equal(gitlabRow(profile, null, "run kadran login first").state, "totp");
  assert.deepEqual(["ok", "failed", "off", "old", "totp"].map((state) => gitlabActions(state as "ok").join()), ["renew,off", "connect,off", "connect", "", ""]);
});

test("düğmeler duruma göre; komut kanalı adıyla söyler", () => {
  assert.deepEqual(channelActions("ok"), ["test", "off"]);
  assert.deepEqual(channelActions("off"), ["connect"]);
  assert.deepEqual(channelActions("missing"), ["connect"]);
  assert.deepEqual(channelActions("unknown"), ["connect", "test", "off"]);
  assert.deepEqual(channelActions("failed"), ["connect", "test", "off"]);
  for (const state of ["old", "totp", "unreachable", "loading"] as const) assert.deepEqual(channelActions(state), [], state);
  assert.deepEqual([notifyLine.connect("gmail"), notifyLine.test("telegram"), notifyLine.off("gmail")], ["notify gmail", "notify test telegram", "notify off gmail"]);
});

test("anlamsız teslim zamanı sayfayı düşürmez", () => {
  for (const last of ["9223372036854775807", "-5", "x", null, {}]) {
    const read = readNotify(fresh({ name: "telegram", state: "NOTIFY_STATE_OK", last_sent_unix: last }));
    assert.ok(read.kind === "fresh");
    assert.equal(read.channels.get("telegram")?.lastSent, null, String(last));
  }
});
