import test from "node:test";
import assert from "node:assert/strict";
import { previewsOf, serverRows, type OverviewApp } from "../src/renderer/lib/applications.ts";
import { attention, siteSummary } from "../src/renderer/lib/overview.ts";
import { canPreview, missingEnv, previewLine, previewsOffLine, validPattern } from "../src/renderer/lib/previews.ts";
import type { AppSpec } from "../src/renderer/lib/types.ts";

const spec = { app_id: "blog", git_host: "github.com", git_repo: "site", git_branch: "main", env: { B: "", A: "", C: "" }, previews: { branches: "*", domain: "p.example.com", env_keys: ["B"] } } as unknown as AppSpec;

test("önizleme yalnız sunucunun kabul ettiği uygulamada önerilir", () => {
  assert.equal(canPreview(spec), true);
  for (const change of [{ git_host: "git.example.com" }, { image: "nginx:1" }, { preview_of: "blog" }, { git_repo: "kadran", git_branch: "catalog" }, { app_id: "a".repeat(28) }]) {
    assert.equal(canPreview({ ...spec, ...change }), false, JSON.stringify(change));
  }
});

test("komut deseni ve alan adını olduğu gibi yazar, boş alan adı ücretsiz adrestir", () => {
  assert.equal(previewLine("blog", "feature/*", "p.example.com"), "app update -previews 'feature/*' -preview-domain p.example.com blog");
  assert.equal(previewLine("blog", "dev", ""), "app update -previews dev -preview-domain auto blog");
  assert.equal(previewsOffLine("blog"), "app update -previews off blog");
  for (const pattern of ["", " ", "off", "-x", "a\nb", "a".repeat(256)]) assert.equal(validPattern(pattern), false, pattern);
  assert.throws(() => previewLine("-x", "*", ""), /invalid/);
});

test("önizlemelere verilmeyen değişkenler adlarıyla söylenir", () => {
  assert.deepEqual(missingEnv(spec), ["A", "C"]);
});

test("önizleme asıl uygulamasına bağlanır ve bozuk dal dikkat listesine girmez", () => {
  const last = { time: "2026-12-29T12:00:00Z", state: "failed", commit: "abcdef1" };
  const app: OverviewApp = { name: "blog", domain: "", repository: "site", branch: "main", replicas: 1, releaseCount: 1, state: "live", last };
  const rows = ["one", "two"].flatMap((target) => serverRows({ target, name: target } as never, [app, { ...app, name: "blog-pre1", branch: "feat/a", previewOf: "blog" }], {}));
  assert.deepEqual(previewsOf(rows[0]!, rows).map((r) => r.key), [rows[1]!.key]);
  assert.deepEqual(previewsOf(rows[1]!, rows), []);
  const names = attention({ rows, checks: new Map(), cards: [], offline: false, now: Date.parse(last.time) }).map((a) => a.params.name);
  assert.deepEqual(names, ["blog", "blog"]);
  const { total, problems } = siteSummary(rows, new Map());
  assert.deepEqual([total, problems], [2, 2]);
});
