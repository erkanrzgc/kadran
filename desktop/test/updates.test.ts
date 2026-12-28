import assert from "node:assert/strict";
import { test } from "node:test";

import { checkOutcome, upgradeCommand } from "../src/renderer/lib/updates.ts";

test("denetim: eski, güncel, daha yeni ve etiketsiz derleme", () => {
  assert.equal(checkOutcome("v0.24.0", "v0.25.0"), "available");
  assert.equal(checkOutcome("v0.9.0", "v0.10.0"), "available");
  assert.equal(checkOutcome("v0.25.0", "v0.25.0"), "current");
  assert.equal(checkOutcome("v0.26.0", "v0.25.0"), "current");
  assert.equal(checkOutcome("dev", "v0.25.0"), "dev");
});

test("yükseltme satırı: özel karakterli ad kabukta tek parça kalır", () => {
  assert.equal(upgradeCommand("hetzner"), "kadran bootstrap -s hetzner");
  assert.equal(upgradeCommand("my server"), "kadran bootstrap -s 'my server'");
  assert.equal(upgradeCommand("a;$(x)"), "kadran bootstrap -s 'a;$(x)'");
  assert.equal(upgradeCommand("it's"), "kadran bootstrap -s 'it''s'");
  assert.equal(upgradeCommand("-x"), "kadran bootstrap -s '-x'");
});
