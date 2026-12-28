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
  const line = (name: string) => upgradeCommand({ name, target: "kadran-client@x", hasAdmin: true });
  assert.equal(line("hetzner"), "kadran bootstrap -s hetzner");
  assert.equal(line("my server"), "kadran bootstrap -s 'my server'");
  assert.equal(line("a;$(x)"), "kadran bootstrap -s 'a;$(x)'");
  assert.equal(line("it's"), "kadran bootstrap -s 'it''s'");
  assert.equal(line("O’Brien‘‚‛"), "kadran bootstrap -s 'O’’Brien‘‘‚‚‛‛'");
  assert.equal(line("-x"), "kadran bootstrap -s '-x'");
});

test("yönetici hedefi kayıtlı olmayan sunucuda -s çalışmaz; satır aynı makineye gider", () => {
  assert.equal(upgradeCommand({ name: "gcp", target: "kadran-client@203.0.113.8" }), "kadran bootstrap root@203.0.113.8");
  assert.equal(upgradeCommand({ name: "gcp", target: "my-alias" }), "kadran bootstrap root@my-alias");
});
