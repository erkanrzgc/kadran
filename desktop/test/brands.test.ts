/** Marka logoları: her sağlayıcının bir simgesi var, arama beklenen sırayı verir. */
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { join } from "node:path";
import { test } from "node:test";

import { BRANDS } from "../src/renderer/lib/brands.ts";
import { PLATFORMS, PROVIDERS, providerView, searchProviders } from "../src/renderer/lib/providers.ts";

const renderer = join(import.meta.dirname, "..", "src", "renderer");

/** Logosu serbest kaynakta olmayanlar; nötr sunucu simgesi alırlar. */
const WITHOUT_LOGO = ["aws", "azure", "ibm-cloud", "kamatera", "leaseweb", "natro", "oracle-cloud", "racknerd", "radore", "tencent-cloud", "turhost"];

test("her sağlayıcı kendi logosunu ya da nötr simgeyi alır", () => {
  const neutral = [...PROVIDERS].filter(([, p]) => p.icon === "server").map(([key]) => key);
  assert.deepEqual(neutral, WITHOUT_LOGO);
  assert.equal(providerView("home-server").icon, "home");
  assert.equal(providerView("hetzner").icon, "hetzner");
  assert.equal(providerView("My host").icon, "server");
  assert.equal(providerView("").icon, "server");
  assert.equal(providerView("__proto__").icon, "server");
  for (const [key, p] of Object.entries(PLATFORMS)) assert.equal(p.icon, key);
});

test("logolar tek ve güvenli yol", () => {
  for (const [name, d] of Object.entries(BRANDS)) assert.match(d, /^[Mm][A-Za-z0-9 .,-]+$/, name);
});

test("harfli rozet kalmadı", async () => {
  for (const file of ["components/PlatformCard.tsx", "components/ServerCards.tsx", "components/DatabaseCard.tsx", "screens/RailwayScreen.tsx", "screens/VercelScreen.tsx"])
    assert.doesNotMatch(await readFile(join(renderer, file), "utf8"), /className=("|\{")rozet/, file);
});

test("arama ad ve anahtarla bulur, büyük küçük harf ve boşluk önemsiz", () => {
  const keys = (q: string, platforms = true) => searchProviders(q, platforms).map((p) => p.key);
  assert.equal(keys("").length, PROVIDERS.size + 2);
  assert.equal(keys("", false).length, PROVIDERS.size);
  assert.deepEqual(keys("  HETZ "), ["hetzner"]);
  assert.deepEqual(keys("google"), ["google-cloud"]);
  assert.deepEqual(keys("akamai"), ["linode"]);
  assert.deepEqual(keys("IONOS"), ["ionos"]);
  assert.deepEqual(keys("ınfomaniak"), []);
  assert.deepEqual(keys("railway"), ["railway"]);
  assert.deepEqual(keys("railway", false), []);
  assert.deepEqual(keys("no such place"), []);
});
