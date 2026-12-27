import test from "node:test";
import assert from "node:assert/strict";
import { deployments, done, logs, services } from "../src/renderer/lib/railway.ts";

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
