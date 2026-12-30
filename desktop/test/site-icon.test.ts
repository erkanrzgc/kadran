import assert from "node:assert/strict";
import { test } from "node:test";

import type { Row } from "../src/renderer/lib/applications.ts";
import { iconCache, iconRequest, initial, plate } from "../src/renderer/lib/site-icon.ts";

const base: Row = { key: "k", place: "server:a@b", label: "Ev", name: "blog", domain: "blog.example.org", state: "live" };
const profile = { name: "Ev", target: "a@b" } as unknown as NonNullable<Row["profile"]>;

test("ikon, alan adı bilinen satır için uygulamanın kendi sitesinden istenir", () => {
  assert.deepEqual(iconRequest({ ...base, profile, checkable: true }), { place: "server", ref: "a@b", name: "blog", domain: "blog.example.org" });
  assert.deepEqual(iconRequest({ ...base, platform: "vercel" }), { place: "vercel", ref: "", name: "blog", domain: "blog.example.org" });
  assert.deepEqual(iconRequest({ ...base, platform: "railway", service: "s1" }), { place: "railway", ref: "s1", name: "blog", domain: "blog.example.org" });
  assert.equal(iconRequest({ ...base, profile, checkable: false }), null);
  assert.equal(iconRequest({ ...base, platform: "vercel", domain: "" }), null);
});

test("aynı sitenin ikonu bir kez okunur; ikonsuz site beş dakika sonra yeniden sorulur", async () => {
  let time = 0, reads = 0, answer = "";
  const cache = iconCache(async () => { reads++; if (!answer) throw new Error("no icon"); return answer; }, () => time);
  const ask = iconRequest({ ...base, platform: "vercel" })!;
  assert.equal(cache.peek(ask), undefined);
  assert.deepEqual(await Promise.all([cache.load(ask), cache.load(ask)]), [null, null]);
  assert.equal(reads, 1);
  assert.equal(cache.peek(ask), null);
  answer = "https://evil.example/x.png";
  time = 5 * 60_000;
  assert.equal(await cache.load(ask), null, "yalnız gömülü resim kabul edilir");
  answer = "data:image/png;base64,AA==";
  time *= 2;
  assert.equal(await cache.load(ask), answer);
  time *= 9;
  assert.equal(await cache.load(ask), answer);
  assert.equal(reads, 3);
});

test("harf, adın ilk harfi ya da rakamıdır", () => {
  assert.deepEqual(["blog", "-9router", "şirket", "--"].map(initial), ["B", "9", "Ş", "?"]);
});

test("zemini olan ikon kareyi doldurur, zeminsiz koyu ve açık ikon karşıt zemin ister", () => {
  const pixels = (count: number, value: number) => Array.from({ length: 100 }, (_, i) => [value, value, value, i < count ? 255 : 0]).flat();
  assert.equal(plate(pixels(100, 10)), "full");
  assert.equal(plate(pixels(40, 10)), "dark");
  assert.equal(plate(pixels(40, 250)), "light");
  assert.equal(plate(pixels(40, 128)), "plain");
  assert.equal(plate(pixels(0, 0)), "plain");
});
