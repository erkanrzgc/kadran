import assert from "node:assert/strict";
import { test } from "node:test";

import { backupLine, nightlyLine, restoreLine } from "../src/renderer/lib/app-backups.ts";
import { storeUpdate, type CatalogApp } from "../src/renderer/lib/catalog.ts";
import type { FleetCard } from "../src/renderer/lib/fleet.ts";
import { validateManagementResult } from "../src/renderer/lib/management-results.ts";
import { addedServices, serviceApps, serviceLine, type ServiceInfo } from "../src/renderer/lib/services.ts";
import type { AppSpec } from "../src/renderer/lib/types.ts";

const ours = { git_owner: "erkanrzgc", git_repo: "kadran", commit_sha: "a".repeat(40) };
const app = (app_id: string, more: object = {}) => ({ spec: { app_id, ...more } });
const cards = [
  { profile: { target: "root@one", name: "one" }, apps: { apps: [
    app("blog", { parts: { items: [{ name: "mysql", source: ours }] } }),
    app("shop", { parts: { items: [{ name: "mysql", source: null }] } }),
    app("site", { parts: null }), app("ready", { image: "docker.io/library/nginx:1" }), app("site-pre1", { preview_of: "site" }),
  ] } },
  { profile: { target: "root@two", name: "two" }, apps: null },
] as unknown as FleetCard[];
const mysql: ServiceInfo = { name: "mysql", title: "MySQL", about: { en: "", tr: "" }, memory_mb: 768, keeps_data: true };

test("a service is offered only where it can be added, with the reason next to the others", () => {
  assert.deepEqual(serviceApps(cards, "mysql").map((a) => [a.id, a.blocked]), [["blog", "added"], ["shop", "taken"], ["site", null], ["ready", "image"]]);
  assert.deepEqual(serviceApps(cards, "nats").map((a) => a.blocked), [null, null, null, "image"]);
});

test("the app's own part is never listed as a ready-made service", () => {
  assert.deepEqual(addedServices(cards, [mysql]).map((a) => [a.server, a.app, a.service.title]), [["one", "blog", "MySQL"]]);
});

test("commands carry checked names only", () => {
  assert.equal(serviceLine("add", "blog", "mysql"), "service add blog mysql");
  assert.equal(serviceLine("remove", "blog", "mysql"), "service remove blog mysql");
  assert.equal(backupLine("blog"), "app backup blog");
  assert.equal(nightlyLine("blog", true), "app update -daily-backup blog");
  assert.equal(nightlyLine("blog", false), "app update -daily-backup=false blog");
  assert.equal(restoreLine("blog", "20261226T223000Z"), "app restore blog 20261226T223000Z");
  for (const bad of ["-x", "blog x", "blog\n", ""]) {
    assert.throws(() => serviceLine("add", bad, "mysql"));
    assert.throws(() => serviceLine("add", "blog", bad));
    assert.throws(() => backupLine(bad));
    assert.throws(() => nightlyLine(bad, true));
    assert.throws(() => restoreLine("blog", bad));
  }
});

test("app backups and parts are checked before the screen reads them", () => {
  const backup = { name: "20261226T223000Z", size: "99", kind: "daily", postgres: true, redis: false };
  const row = { id: "blog", daily: true, state: "read", backups: [backup] };
  const valid = { supported: true, apps: [row] };
  assert.equal(validateManagementResult("apps.backups", valid), valid);
  for (const bad of [{ apps: [] }, { supported: true, apps: null }, { supported: true, apps: [{ ...row, id: "-x" }] }, { supported: true, apps: [{ ...row, state: "ok" }] },
    { supported: true, apps: [{ ...row, backups: [{ ...backup, name: "x" }] }] }, { supported: true, apps: [{ ...row, backups: [{ ...backup, redis: 1 }] }] }]) {
    assert.throws(() => validateManagementResult("apps.backups", bad), /invalid/, JSON.stringify(bad));
  }
});

test("a store app says it has an update only when its live commit is known and different", () => {
  const recipe = { id: "n8n", commit: "b".repeat(40) } as CatalogApp;
  const spec = { git_owner: "erkanrzgc", git_repo: "kadran", git_branch: "catalog", dockerfile_path: "n8n/Dockerfile" } as AppSpec;
  assert.equal(storeUpdate([recipe], spec, "a".repeat(40)), true);
  assert.equal(storeUpdate([recipe], spec, recipe.commit), false);
  assert.equal(storeUpdate([recipe], spec, undefined), false);
  assert.equal(storeUpdate([recipe], { ...spec, dockerfile_path: "Dockerfile" }, "a".repeat(40)), false);
  assert.equal(storeUpdate([recipe], { ...spec, git_owner: "someone" }, "a".repeat(40)), false);
  assert.equal(storeUpdate([recipe], { ...spec, image: "docker.io/x/y:1" }, "a".repeat(40)), false);
});
