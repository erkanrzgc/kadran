import test from "node:test";
import assert from "node:assert/strict";
import { Operations, type Notice } from "../src/renderer/lib/operations.ts";

test("aynı hedefte ikinci işlem başlamaz, sonuç dinleyene ulaşır", async () => {
  const ops = new Operations();
  const seen: [Notice | undefined, number][] = [];
  ops.listeners.add((notice) => seen.push([notice, ops.pending.size]));
  let finish: (result: string) => void = () => {};
  const first = ops.start("k", "web", () => new Promise((resolve) => { finish = resolve; }));
  await ops.start("k", "web", () => assert.fail("ikinci işlem koştu"));
  finish("rw.restarted");
  await first;
  assert.deepEqual(seen, [[undefined, 1], [{ label: "web", result: "rw.restarted" }, 0]]);
  assert.deepEqual(ops.takeUnread(), []);
});

test("ekran yokken biten işlemlerin sonucu sonraki ekrana bir kez verilir", async () => {
  const ops = new Operations();
  await ops.start("a", "web", async () => "rw.unknown");
  await ops.start("b", "api", async () => "rw.restarted");
  assert.deepEqual(ops.takeUnread(), [{ label: "web", result: "rw.unknown" }, { label: "api", result: "rw.restarted" }]);
  assert.deepEqual(ops.takeUnread(), []);
});
