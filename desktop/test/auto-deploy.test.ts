import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { autoView, outcomeKey, validAutoDeploy, alarmTitle, alarmDetail, checkError, branchCommand, fleetMarks } from "../src/renderer/lib/auto-deploy.ts";
import { translate } from "../src/renderer/lib/i18n.ts";
import { validateManagementResult } from "../src/renderer/lib/management-results.ts";

const off = { enabled: false, paused: false, branch: "", seen_sha: "", checked_at: null,
  attempt_sha: "", release_id: "", outcome: "", detail: "", attempted_at: null, check_error: "" };
const time = "2026-01-02T10:00:00.123456789Z";
const on = { ...off, enabled: true, branch: "main", seen_sha: "a".repeat(40), checked_at: time };
const failed = { ...on, outcome: "build_failed", attempt_sha: on.seen_sha, attempted_at: time };
const spec = { app_id: "blog", git_host: "github.com", git_owner: "team", git_repo: "site", git_branch: "main",
  dockerfile_path: "Dockerfile", health_path: "/", domain: "", container_port: 80, replicas: 1,
  limits: { memory_bytes: "0", cpu_millis: 0, blkio_weight: 0 }, env: {}, build_args: {}, volumes: [] };
const app = { spec, created_at: null, updated_at: null, release_count: 0 };

test("eski sunucu ve proto null değeri kapalı sayılmaz", () => {
  for (const a of [app, { ...app, auto_deploy: null }]) {
    validateManagementResult("apps.get", { app: a, releases: [] });
    assert.deepEqual(autoView(a), { state: "older", action: null, mark: null, branch: "main" });
  }
  assert.deepEqual(autoView({ ...app, auto_deploy: off, spec: { ...spec, git_host: "git.example" } }),
    { state: "unavailable", action: null, mark: null, branch: "main" });
});

test("komut yalnız geçerli uygulama adıyla hazırlanır", () => {
  for (const app_id of ["a b", "blog\n", "-live", ""]) {
    const bad = { ...app, spec: { ...spec, app_id }, auto_deploy: off };
    assert.throws(() => validateManagementResult("apps.list", { apps: [bad] }), /invalid/);
    assert.throws(() => validateManagementResult("apps.get", { app: bad, releases: [] }), /invalid/);
  }
});

test("bozuk yanıt hem listede hem ayrıntıda reddedilir", () => {
  for (const data of [off, on, failed, { ...off, attempted_at: time, attempt_sha: on.seen_sha, outcome: "interrupted" }]) {
    assert.ok(validAutoDeploy(data));
  }
  // Dal, iki okumanın arasında değişti: liste düşmez.
  validateManagementResult("apps.list", { apps: [{ ...app, auto_deploy: { ...on, branch: "other" } }] });
  for (const data of [[], {}, false, { ...on, enabled: 1 }, { ...off, paused: 1 }, { ...on, branch: "" },
    { ...on, checked_at: "2026-02-31T10:00:00Z" }, { ...on, seen_sha: "bad" }, { ...on, check_error: 1 },
    { ...failed, attempted_at: null }, { ...failed, attempt_sha: "" }, { ...failed, detail: {} }, { ...failed, outcome: 1 }]) {
    const bad = { ...app, auto_deploy: data };
    assert.throws(() => validateManagementResult("apps.list", { apps: [bad] }), /invalid/);
    assert.throws(() => validateManagementResult("apps.get", { app: bad, releases: [] }), /invalid/);
  }
});

test("durum, komut ve küçük işaret birbirinden ayrılır", () => {
  const view = (auto_deploy: typeof off | typeof on) => autoView({ ...app, auto_deploy });
  assert.deepEqual(view(off), { state: "off", action: "on", mark: null, branch: "main" });
  assert.deepEqual(view(on), { state: "on", action: "off", mark: "on", branch: "main" });
  // Uygulama ile izleme ayrı okunur; arada dal değiştiyse izlenen dal yazılır.
  assert.equal(view({ ...on, branch: "staging" }).branch, "staging");
  assert.deepEqual(view({ ...on, paused: true, branch: "old" }), { state: "paused", action: "again", mark: "paused", branch: "main" });
  assert.equal(view({ ...on, check_error: "quota" }).mark, "failed");
  for (const outcome of ["failed", "build_failed", "proxy_pending", "drain_failed", "interrupted", "timed_out", "pre_deploy_failed", "post_deploy_failed"]) {
    assert.equal(view({ ...failed, outcome }).mark, "failed");
  }
});

test("taze kod için yalnız tek ve güvenli dal değişikliği hazırlanır", () => {
  assert.equal(branchCommand("blog", { git_branch: "fix/v1.2" }), "app update -branch=fix/v1.2 blog");
  for (const change of [{ git_branch: "main", env: { TOKEN: "secret" } }, { git_branch: "main", replicas: 2 },
    { git_branch: "main -env X" }, { git_branch: "x'foo" }, { git_branch: "-live" }, {}]) {
    assert.equal(branchCommand("blog", change), undefined);
  }
});

test("yeni sonuç kodu başarı veya hata sayılmaz", () => {
  for (const outcome of ["future", "SUCCESS", "constructor", "__proto__"]) {
    const data = { ...failed, outcome };
    validateManagementResult("apps.get", { app: { ...app, auto_deploy: data }, releases: [] });
    assert.equal(autoView({ ...app, auto_deploy: data }).mark, "unknown");
  }
});

test("filo işareti yalnız doğru sunucudaki güncel uygulamadan gelir", () => {
  const row = { name: "blog", profile: { target: "a" }, app: { branch: "main", repository: "site" }, state: "live" };
  const cards = ["a", "b"].map((target, i) => ({ profile: { target }, apps: { apps: [{ ...app, auto_deploy: i ? failed : on }] } }));
  const mark = fleetMarks(cards);
  assert.equal(mark(row), "on");
  assert.equal(mark({ ...row, profile: { target: "b" } }), "failed");
  for (const change of [{ seen: time }, { locked: true }, { state: "failed" }, { profile: undefined }, { name: "other" },
    { app: { ...row.app, branch: "changed" } }, { app: { ...row.app, repository: "other" } }]) {
    assert.equal(mark({ ...row, ...change }), null);
  }
});

for (const lang of ["en", "tr"]) {
  const dict = JSON.parse(readFileSync(new URL(`../src/renderer/i18n/${lang}.json`, import.meta.url), "utf8"));
  const t = (key: string) => translate(dict, {}, key);
  test(`${lang} sonuç ve alarm metni`, () => {
    assert.equal(translate(dict, {}, "auto.state.on", { branch: "prod" }), lang === "en" ? "On · prod" : "Açık · prod");
    assert.equal(t("auto.action.again"), lang === "en" ? "Turn on again" : "Yeniden aç");
    assert.equal(checkError("GitHub rate limit reached.", t), t("auto.limit", { site: "GitHub" }));
    assert.equal(checkError("GitLab rate limit reached.", t), t("auto.limit", { site: "GitLab" }));
    assert.equal(checkError("Cannot read the branch. Check the GitHub connection and branch.", t), t("auto.connection", { site: "GitHub" }));
    assert.equal(checkError("success", t), t("auto.checkUnknown"));

    for (const word of ["future", "SUCCESS", "constructor", "__proto__"]) {
      assert.equal(t(`auto.outcome.${outcomeKey(word)}`), lang === "en" ? "Unknown outcome" : "Sonuç bilinmiyor");
    }
    const kind = "auto_deploy_failed";
    assert.equal(alarmTitle(kind, t), lang === "en" ? "Auto-deploy needs attention" : "Otomatik dağıtımı kontrol edin");
    assert.equal(alarmDetail(kind, "Build failed. Check the release and deploy manually.", t), t("auto.outcome.build_failed"));
    assert.equal(alarmTitle("disk_low", t), lang === "en" ? "Disk is almost full" : "Disk dolmak üzere");
    assert.equal(alarmTitle("future_kind", t), "future_kind");
    assert.equal(alarmDetail(kind, "future", t), t("auto.outcome.unknown"));
    assert.equal(alarmDetail(kind, "Deployed.", t), t("auto.outcome.unknown"));
    assert.equal(alarmDetail("disk_low", "detail", t), "detail");
  });
}

test("başka depoya geçen ad ve süresi dolan dağıtım kendi cümlesiyle yazılır", () => {
  const t = (key: string) => key;
  const moved = "This name now points to another repository. Turn auto-deploy off and on again to trust it.";
  assert.equal(checkError(moved, t), t("auto.repository"));
  assert.equal(checkError("Cannot read the repository. Check the GitHub connection and repository.", t), t("auto.repositoryUnread", { site: "GitHub" }));
  assert.equal(alarmDetail("auto_deploy_failed", moved, t), t("auto.repository"));
  assert.equal(alarmDetail("auto_deploy_failed", "Stopped after 45 minutes. Check the release and deploy manually.", t), t("auto.outcome.timed_out"));
});
