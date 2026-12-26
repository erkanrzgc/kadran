import assert from "node:assert/strict";
import { test } from "node:test";

import { prepareLine, nextTarget, setRunning, type ConsoleTarget } from "../src/renderer/lib/consoleTarget.ts";

const idle = (server: string): ConsoleTarget => ({ server, pending: null, running: false });

test("use without connection changes console server", () => {
  const t = nextTarget(idle(""), { kind: "use", server: "hetzner" });
  assert.equal(t.server, "hetzner");
  assert.equal(t.pending, null);
});

test("gui null keeps console server", () => {
  const t = nextTarget(idle("hetzner"), { kind: "gui", server: null });
  assert.deepEqual(t, idle("hetzner"));
  // Çalışırken de bekleyen bir değişiklik doğmaz.
  const busy = nextTarget({ server: "hetzner", pending: null, running: true }, { kind: "gui", server: null });
  assert.equal(busy.pending, null);
});

test("change while running waits for done", () => {
  let t: ConsoleTarget = { server: "hetzner", pending: null, running: true };
  t = nextTarget(t, { kind: "gui", server: "gcp" });
  assert.equal(t.server, "hetzner");
  assert.equal(t.pending, "gcp");
  t = nextTarget(t, { kind: "done" });
  assert.equal(t.server, "gcp");
  assert.equal(t.pending, null);
  assert.equal(t.running, false);
});

test("use while running waits for done", () => {
  let t = setRunning(idle("hetzner"), true);
  t = nextTarget(t, { kind: "use", server: "totp" });
  assert.equal(t.server, "hetzner");
  assert.equal(setRunning(t, false).server, "totp");
});

test("done without pending keeps server", () => {
  const t = nextTarget({ server: "gcp", pending: null, running: true }, { kind: "done" });
  assert.deepEqual(t, idle("gcp"));
});

test("giriş yalnız boş konsola hazırlanır", () => {
  const free = { busy: false, awaitingInput: false, held: false, line: "", draft: "" };
  assert.deepEqual(prepareLine("a", "login", free), { server: "a", line: "login" });
  for (const patch of [{ busy: true }, { awaitingInput: true }, { held: true }, { line: "status" }, { line: "login -h" }, { line: "login", draft: "status" }])
    assert.equal(prepareLine("b", "login", { ...free, ...patch }), null);
  // Dokunulmamış hazır satır taslak sayılmaz: ikinci sunucunun düğmesi de çalışır.
  for (const line of ["login", " ", "db backup shop"]) assert.equal(prepareLine("b", "login", { ...free, line }), null);
  const line = "redis backup shop";
  assert.deepEqual(prepareLine("b", "login", { ...free, line, draft: line, prepared: line }), { server: "b", line: "login" });
  assert.equal(prepareLine("b", "login", { ...free, line, draft: "status", prepared: line }), null);
});
