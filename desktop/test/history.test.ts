import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";

import { historyFailure, hostSeries, hourSlots, parseHistory, smoothPath, type History } from "../src/renderer/lib/history.ts";

const HOUR = 3600;
const base = 1_791_630_000 - (1_791_630_000 % HOUR);
const history = (over: Partial<History> = {}): History => ({ at: base + 600, step: 300, traffic: [], host: [], ...over });

test("sahte sunucunun yanıtı okunur; bozuk alan sıfır sayılmaz", async () => {
  const raw = JSON.parse(await readFile(new URL("./fixtures/history.json", import.meta.url), "utf8")) as Record<string, unknown>;
  const h = parseHistory(raw);
  assert.ok(h.traffic.length > 0 && h.host.length > 0);
  for (const bad of [{ step_seconds: "0" }, { at_unix: null }, { traffic: null }, { traffic: [{ hour_unix: "x" }] }, { host: [null] }]) {
    assert.throws(() => parseHistory({ ...raw, ...bad }), /invalid history/, JSON.stringify(bad));
  }
  assert.throws(() => parseHistory(null), /invalid history/);
});

test("ölçülmeyen saat boş kalır, eksik ölçülen saat söylenir", () => {
  const slots = hourSlots(history({ traffic: [
    { hour: base - 2 * HOUR, requests: 0, errors: 0, covered: 3600 },
    { hour: base - HOUR, requests: 9, errors: 1, covered: 900 },
    { hour: base, requests: 4, errors: 0, covered: 590 },
  ] }), 4);
  assert.deepEqual(slots, [
    { hour: base - 3 * HOUR, requests: null, errors: 0, partial: false },
    { hour: base - 2 * HOUR, requests: 0, errors: 0, partial: false },
    { hour: base - HOUR, requests: 9, errors: 1, partial: true },
    // Süren saat: geçen 600 saniyenin tamamı ölçüldü.
    { hour: base, requests: 4, errors: 0, partial: false },
  ]);
  assert.equal(hourSlots(history()).length, 24);
});

test("kaynak ölçümünün eksiği çizgide boşluktur", () => {
  const p = (at: number) => ({ at, cpu: 1, memory: null, disk: 2, netRx: 3, netTx: 4 });
  const { times, points } = hostSeries(history({ host: [p(base), p(base + 610)] }), 1);
  assert.equal(points.length, 12);
  assert.equal(times.at(-1), base + 600);
  assert.deepEqual(points.map((x) => x !== null).slice(-3), [true, false, true]);
});

test("ölçülemeyen kaynak null, bilinen oran yüzdedir", () => {
  const point = (over: object) => parseHistory({ at_unix: "1", step_seconds: "300", traffic: [], host: [{ at_unix: "1", ...over }] }).host[0]!;
  assert.deepEqual(point({ cpu_permille: 125, memory_used_bytes: "1", memory_total_bytes: "4" }), { at: 1, cpu: 12.5, memory: 25, disk: null, netRx: null, netTx: null });
  assert.equal(point({ cpu_permille: null, disk_used_bytes: "1", disk_total_bytes: "0" }).disk, null);
});

test("yumuşak eğri değerlerin dışına çıkmaz", () => {
  const values = [0, 0, 10, 0, 3, 8, 8, 0];
  const ys = [...smoothPath(values, 70, 100, 10).matchAll(/ (-?\d+\.\d)(?= |$|C)/g)].map((m) => Number(m[1]));
  assert.ok(ys.length > values.length);
  for (const y of ys) assert.ok(y >= 0 && y <= 100, String(y));
  assert.equal(smoothPath([1], 10, 10, 1), "");
});

test("eski sunucu hata değildir", () => {
  assert.equal(historyFailure(new Error('rpc error: code = Unimplemented desc = unknown method GetHistory for service kadran.v1.KadranService')), "unsupported");
  assert.equal(historyFailure(new Error("rpc error: code = Unavailable")), "failed");
});
