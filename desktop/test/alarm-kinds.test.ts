import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";

import { alarmKindKey, WATCHED, watchState } from "../src/renderer/lib/alarm-kinds.ts";
import type { FleetCard } from "../src/renderer/lib/fleet.ts";

const card = (version: string, kinds: string[] | null) => ({
  status: { daemon_version: version },
  alarms: kinds === null ? null : { alarms: kinds.map((kind) => ({ kind })) },
}) as unknown as FleetCard;

test("sunucunun bildiği her alarm türünün adı var ve sayfada izleniyor", async () => {
  const src = await readFile(new URL("../../internal/alarm/alarm.go", import.meta.url), "utf8");
  const kinds = [...src.matchAll(/^\tKind\w+\s*= "(\w+)"/gm)].map((m) => m[1]!);
  assert.ok(kinds.length > 10);
  const en = JSON.parse(await readFile(new URL("../src/renderer/i18n/en.json", import.meta.url), "utf8")) as Record<string, string>;
  const watched: string[] = Object.values(WATCHED).flat().map(({ id }) => id);
  for (const kind of kinds) {
    assert.ok(en[alarmKindKey(kind) ?? ""], `adı yok: ${kind}`);
    assert.ok(kind === "login_recovery" || watched.includes(kind), `izlenenlerde yok: ${kind}`);
  }
  assert.equal(alarmKindKey("future"), null);
});

test("sorun yok yalnız o koşulu izleyen ve okunan sunucular için denir", () => {
  const crash = { id: "app_crashing", since: "31" };
  assert.equal(watchState({ id: "disk_low" }, [card("v0.20.0", [])]).text, "watch.ok");
  assert.deepEqual(watchState({ id: "disk_low" }, [card("v0.31.0", []), card("v0.31.0", null)]), { text: "watch.ok_some", tone: "ok", count: 1, version: "" });
  assert.equal(watchState({ id: "disk_low" }, [card("v0.31.0", null)]).text, "watch.unknown");
  assert.deepEqual(watchState({ id: "disk_low" }, [card("v0.31.0", ["disk_low", "disk_low"])]), { text: "watch.open", tone: "bad", count: 2, version: "" });
  assert.equal(watchState(crash, [card("v0.30.0", [])]).text, "watch.needs");
  assert.equal(watchState(crash, [card("", [])]).text, "watch.needs");
  assert.equal(watchState(crash, [card("v1.0.0", [])]).text, "watch.ok");
  assert.deepEqual(watchState(crash, [card("v0.30.0", []), card("v0.31.0-rc1", [])]), { text: "watch.ok_some", tone: "ok", count: 1, version: "" });
  const slow = { id: "app_slow", since: "32.1" };
  assert.deepEqual(watchState(slow, [card("v0.32.0", [])]), { text: "watch.needs", tone: "muted", count: 0, version: "32.1" });
  for (const v of ["v0.32.1", "v0.32.10", "v0.33.0"]) assert.equal(watchState(slow, [card(v, [])]).text, "watch.ok", v);
});
