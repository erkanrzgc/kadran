/**
 * Trafik yoklaması (K-180): geç gelen yanıt, pencere küçültüldükten, adresler
 * gizlendikten ya da oturum kapandıktan sonra ekrana adres koymaz.
 */

import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";

import { parseTraffic, trafficView, type Traffic, type TrafficView } from "../src/renderer/lib/traffic.ts";
import { trafficPoll } from "../src/renderer/lib/traffic-poll.ts";

const answer = parseTraffic(JSON.parse(readFileSync(join(import.meta.dirname, "fixtures", "traffic.json"), "utf8")));

/** Yanıtı testin verdiği sunucu. */
function rig() {
  const pending: { resolve: (t: Traffic) => void; reject: (e: Error) => void }[] = [];
  const screen = { view: trafficView.initial as TrafficView };
  let asked = 0;
  const poll = trafficPoll(
    () => { asked += 1; return new Promise<Traffic>((resolve, reject) => void pending.push({ resolve, reject })); },
    (step) => { screen.view = step(screen.view); },
    () => 1_000,
  );
  return { poll, screen, pending, asked: () => asked, addresses: () => screen.view.traffic?.visitors.length ?? 0 };
}

test("one question at a time, and its answer is shown", async () => {
  const r = rig();
  const first = r.poll.tick();
  await r.poll.tick();
  assert.equal(r.asked(), 1);
  r.pending[0]!.resolve(answer);
  await first;
  assert.deepEqual([r.screen.view.state, r.addresses()], ["live", 2]);
  void r.poll.tick();
  assert.equal(r.asked(), 2);
});

test("hiding the window clears the addresses and drops the answer on its way", async () => {
  const r = rig();
  const shown = r.poll.tick();
  r.pending[0]!.resolve(answer);
  await shown;
  const late = r.poll.tick();
  r.poll.forget();
  assert.equal(r.addresses(), 0);
  assert.equal(r.screen.view.traffic?.requests, answer.requests, "hiding the window dropped the numbers");
  r.pending[1]!.resolve(answer);
  await late;
  assert.equal(r.addresses(), 0, "a late answer brought the addresses back");
  // Pencere dönünce eski istek beklenmeden yeniden sorulur.
  const again = r.poll.tick();
  assert.equal(r.asked(), 3);
  r.pending[2]!.resolve(answer);
  await again;
  assert.equal(r.addresses(), 2);
});

test("a dropped question does not let two run at once", async () => {
  const r = rig();
  const old = r.poll.tick();
  r.poll.forget();
  void r.poll.tick();
  r.pending[0]!.resolve(answer);
  await old;
  await r.poll.tick();
  assert.equal(r.asked(), 2);
});

test("a stopped page takes no answer and asks nothing", async () => {
  for (const end of ["resolve", "reject"] as const) {
    const r = rig();
    const last = r.poll.tick();
    r.poll.stop();
    if (end === "resolve") r.pending[0]!.resolve(answer);
    else r.pending[0]!.reject(new Error("session expired"));
    await last;
    assert.equal(r.screen.view, trafficView.initial);
    await r.poll.tick();
    assert.equal(r.asked(), 1);
  }
});

test("a sign-in and an old server end the questions; a short failure does not", async () => {
  for (const [message, state, questions] of [
    ['TOTP is on for this server: sign in with "kadran login"', "signin", 2],
    ["rpc error: code = Unimplemented desc = unknown method GetTraffic", "unsupported", 2],
    ["rpc error: code = Internal desc = could not read traffic", "failed", 3],
  ] as const) {
    const r = rig();
    const good = r.poll.tick();
    r.pending[0]!.resolve(answer);
    await good;
    const bad = r.poll.tick();
    r.pending[1]!.reject(new Error(message));
    await bad;
    assert.deepEqual([r.screen.view.state, r.addresses()], [state, 0]);
    void r.poll.tick();
    assert.equal(r.asked(), questions, message);
  }
});
