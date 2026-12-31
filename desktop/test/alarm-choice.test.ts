import assert from "node:assert/strict";
import { test } from "node:test";

import { CHOICES, fromClock, toClock, withMuted } from "../src/renderer/lib/alarm-choice.ts";
import { alarmKindKey } from "../src/renderer/lib/alarm-kinds.ts";
import { resetLook } from "../src/renderer/lib/theme-switch.ts";
import { defaultAppearance } from "../src/shared/appearance.ts";

test("her tür bir kez seçilebilir ve adı vardır", () => {
  const kinds = CHOICES.flatMap(({ kinds }) => kinds);
  assert.equal(new Set(kinds).size, kinds.length);
  for (const kind of kinds) assert.ok(alarmKindKey(kind), kind);
});

test("tür kapatılır ve açılır, liste değişmeden yenisi döner", () => {
  const before = ["redis_down"];
  assert.deepEqual(withMuted(before, "disk_low", false), ["disk_low", "redis_down"]);
  assert.deepEqual(withMuted(before, "redis_down", false), ["redis_down"]);
  assert.deepEqual(withMuted(before, "redis_down", true), []);
  assert.deepEqual(before, ["redis_down"]);
});

test("saat yazılır ve okunur; yarım saat alınmaz", () => {
  for (const [minutes, text] of [[0, "00:00"], [1380, "23:00"], [485, "08:05"], [1439, "23:59"]] as const) {
    assert.equal(toClock(minutes), text);
    assert.equal(fromClock(text), minutes);
  }
  for (const bad of ["", "8:00", "24:00", "12:60"]) assert.equal(fromClock(bad), null, bad);
});

test("görünümü sıfırlamak bildirim seçimlerini geri açmaz", () => {
  const chosen = { ...defaultAppearance(), theme: "dark" as const, mutedAlarms: ["disk_low"], quietHours: { enabled: true, from: 0, to: 60 } };
  const reset = resetLook(defaultAppearance(), chosen);
  assert.equal(reset.theme, "light");
  assert.deepEqual([reset.mutedAlarms, reset.quietHours], [["disk_low"], { enabled: true, from: 0, to: 60 }]);
});
