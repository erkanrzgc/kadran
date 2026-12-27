import test from "node:test";
import assert from "node:assert/strict";
import { cardNote, deployments, done, failure, isBad, logs, operationFailure, services, stateKey } from "../src/renderer/lib/railway.ts";

const web = { key: "p/e/s", name: "web", project: "shop", environment: "production", address: "web.example.org", state: "SUCCESS", stopped: false, deployedAt: 10 };

test("Railway servisleri doğrulanır, bozuk yanıt boş liste sayılmaz", () => {
  const list = { services: [web, { ...web, key: "p/e/new", address: "", state: "", deployedAt: 0 }], incomplete: false };
  assert.deepEqual(services(list), list);
  for (const bad of [null, {}, { services: null, incomplete: false }, { services: [web] }, { services: [web, web], incomplete: false }]) {
    assert.throws(() => services(bad), /Unrecognised Railway response/);
  }
  for (const change of [{ key: "" }, { name: "" }, { address: "web.example.org/x" }, { address: "javascript:1" }, { state: "<b>" }, { stopped: 0 }, { deployedAt: -1 }]) {
    assert.throws(() => services({ services: [{ ...web, ...change }], incomplete: false }), JSON.stringify(change));
  }
});

test("Railway yayınları ve logları doğrulanır", () => {
  const row = { id: "d1", state: "FAILED", createdAt: 10, commitMessage: "Add checkout" };
  assert.deepEqual(deployments([row]), [row]);
  assert.throws(() => deployments([row, row]));
  assert.throws(() => deployments([{ ...row, commitMessage: "a\nb" }]));
  assert.deepEqual(logs([{ at: 1, message: "" }]), [{ at: 1, message: "" }]);
  assert.throws(() => logs([{ at: 0, message: "x" }]));
  assert.equal(done(false), false);
  assert.throws(() => done("true"));
});

test("işlem hatası kesin değilse sonuç bilinmiyor denir", () => {
  assert.equal(failure("Sign in with railway login."), "vc.login");
  assert.equal(failure("private detail"), "rw.error");
  assert.equal(operationFailure("private detail"), "rw.unknown");
  assert.equal(operationFailure("Railway refused the request."), "rw.refused");
});

test("durumlar: bilinmeyen gizlenmez, bozuk olan işaretlenir", () => {
  assert.equal(stateKey("SUCCESS"), "rw.SUCCESS");
  assert.equal(stateKey("NEW_STATE"), undefined);
  assert.deepEqual(["FAILED", "CRASHED", "SUCCESS", "REMOVED"].map(isBad), [true, true, false, false]);
});

test("kart: adlar, eksik liste ve hata ayrı söylenir", () => {
  assert.deepEqual(cardNote({ services: [web, { ...web, key: "p/staging/s" }], incomplete: true }, null), { names: "web" });
  assert.deepEqual(cardNote({ services: [], incomplete: true }, null), { key: "rw.partial" });
  assert.deepEqual(cardNote({ services: [], incomplete: false }, null), { key: "rw.empty" });
  assert.deepEqual(cardNote(null, "Sign in with railway login."), { key: "vc.signIn" });
  assert.deepEqual(cardNote(null, null), { key: "resource.loading" });
});
