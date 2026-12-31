/**
 * Şablonlu t(`…${x}…`) çağrıları: i18n.test.ts yalnızca sabit t("…") anahtarlarını
 * görür. Burada her şablonlu çağrı bir "aile"ye bağlanır, ailenin olası üyeleri
 * kaynaktaki sabit dizilerden / proto sıralamalarından çıkarılır ve en+tr'de var
 * olduğu doğrulanır. Kaynakta yeni bir şablonlu çağrı belirir ama burada aile
 * tanımlanmazsa test düşer (ve tersi: kaynakta artık olmayan aile de düşer).
 */

import { WATCHED } from "../src/renderer/lib/alarm-kinds.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { readdir, readFile } from "node:fs/promises";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

import { OUTCOMES, SWITCHES, TOOLS } from "../src/renderer/lib/agents.ts";
import { BACKUP_KINDS } from "../src/renderer/lib/app-backups.ts";
import { BUILD_KINDS } from "../src/renderer/lib/builds.ts";
import { outcomes } from "../src/renderer/lib/auto-deploy.ts";
import { OUTCOME_KEYS } from "../src/renderer/lib/chain.ts";
import { HISTORY_RANGES } from "../src/renderer/lib/history.ts";
import { CONTACT, GUIDES, SHORTCUTS } from "../src/renderer/lib/help.ts";
import { CATEGORIES } from "../src/renderer/lib/catalog.ts";
import { CHANNELS } from "../src/renderer/lib/integrations.ts";
import { CHECKS, SAID } from "../src/renderer/lib/problem-check.ts";
import { FIXES } from "../src/renderer/lib/fixes.ts";
import { SEARCH_GROUPS, SEARCH_PAGES, SETTINGS_SECTIONS } from "../src/renderer/lib/search.ts";
import { SIGN_IN_POLICIES } from "../src/renderer/lib/sign-in.ts";
import { THEMES } from "../src/shared/appearance.ts";
import { VYNK_ERRORS } from "../src/renderer/lib/vynk.ts";

const here = dirname(fileURLToPath(import.meta.url));
const rendererDir = join(here, "..", "src", "renderer");
const protoPath = join(here, "..", "..", "proto", "kadran", "v1", "api.proto");

async function sourceFiles(dir: string): Promise<string[]> {
  const out: string[] = [];
  for (const entry of await readdir(dir, { withFileTypes: true })) {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) {
      if (entry.name !== "icons") out.push(...(await sourceFiles(path)));
    } else if (/\.(ts|tsx)$/.test(entry.name)) out.push(path);
  }
  return out;
}

const dict = async (lang: string) => JSON.parse(await readFile(join(rendererDir, "i18n", `${lang}.json`), "utf8")) as Record<string, string>;

/** proto dosyasındaki bir enum'un değer adları. */
function protoEnum(proto: string, name: string): string[] {
  const body = proto.match(new RegExp(`enum ${name} \{([^}]*)\}`))?.[1];
  assert.ok(body, `proto: ${name} bulunamadı`);
  return [...body.matchAll(/^\s*([A-Z0-9_]+)\s*=/gm)].map((m) => m[1]!);
}

/** AppsScreen'deki sekmeler: `DETAIL_TABS`ın adları, `apps.tab_${name}`. */
function appTabs(src: string): string[] {
  const list = /const DETAIL_TABS[^=]*= \[([\s\S]*?)\];/.exec(src)?.[1];
  assert.ok(list, "AppsScreen: DETAIL_TABS bulunamadı");
  return [...list.matchAll(/name: "([^"]+)"/g)].map((m) => m[1]!);
}

test("şablonlu t(`…`) çağrılarının her ailesi tanımlı ve üyeleri en+tr'de var", async () => {
  const proto = await readFile(protoPath, "utf8");
  const appsSrc = await readFile(join(rendererDir, "screens", "AppsScreen.tsx"), "utf8");
  const actions = ["deploy", "rollback", "delete"]; // OperationDialog.tsx AppAction

  const families: Record<string, readonly string[]> = {
    "sites.${}": ["open", "responds", "error", "certificate_problem", "no_answer", "ok", "warn", "bad", "muted",
      "never", "inactive", "unknown", "outside_history", "failed", "stored"],
    "domains.${}": ["server", "elsewhere", "missing"],
    "store.category.${}": ["all", ...CATEGORIES],
    "form.kind.${}": BUILD_KINDS,
    "store.need.${}": ["postgres", "redis"],
    "vynk.error.${}": VYNK_ERRORS,
    "vynk.state.${}": ["missing", "running", "stopped", "unknown"],
    "services.blocked.${}": ["image", "added", "taken"],
    "appbackups.kind.${}": BACKUP_KINDS,
    "store.fit.${}": ["fits", "memory", "disk", "arch", "unknown"],
    "store.login.${}": ["signup", "secret", "default", "logs", "none", "public"],
    "help.topic.${}": [...GUIDES, ...CONTACT].map((h) => h.topic),
    "help.about.${}": [...GUIDES, ...CONTACT].map((h) => h.topic),
    "help.key.${}": SHORTCUTS.map((s) => s.key),
    "integrations.about.${}": ["github", "gitlab", ...CHANNELS],
    "integrations.action.${}": ["connect", "renew", "test", "off"],
    "security.action.${}": ["close", "open"],
    "security.state.${}": ["loading", "totp", "unreachable", "old", "missing", "unknown"],
    "security.fail2ban.${}": ["none", "stopped", "running", "broken", "unknown"],
    "security.fail2ban_note.${}": ["none", "stopped", "running", "broken", "unknown"],
    "operation.${}_title": actions,
    "operation.${}_body": actions,
    "action.${}": actions,
    "jobs.${}": ["pre", "post"],
    "removal.${}": ["show", "clean", "keep", "delete"],
    "jobs.${}_help": ["pre", "post"],
    "jobs.${}_none": ["pre", "post"],
    "db.${}": ["db", "redis", "running", "stopped", "creating", "deleting", "upgrade", "delete"],
    "db.resume_${}": ["creating", "deleting"],
    "auto.outcome.${}": outcomes,
    "auto.mark.${}": ["on", "failed", "paused", "unknown"],
    "auto.state.${}": ["on", "off", "paused", "older", "unavailable"],
    "auto.action.${}": ["on", "off", "again"],
    "outcome.${}": [...OUTCOME_KEYS, "unspecified"],
    "alarm.${}": protoEnum(proto, "AlarmSeverity"),
    "watch.${}": Object.keys(WATCHED),
    "pages.${}": ["maintenance", "error"],
    "pages.${}_empty": ["maintenance", "error"],
    "fix.${}.see": FIXES.map(({ id }) => id),
    "fix.${}.why": FIXES.map(({ id }) => id),
    "check.${}": CHECKS,
    "check.level.${}": ["ok", "warn", "bad", "unknown"],
    "check.said.${}": SAID,
    "quiet.${}": ["from", "to"],
    "history.${}": Object.keys(HISTORY_RANGES),
    "release.${}": protoEnum(proto, "ReleaseStatus"),
    "apps.tab_${}": appTabs(appsSrc),
    "settings.section.${}": SETTINGS_SECTIONS.map(({ key }) => key),
    "search.group.${}": SEARCH_GROUPS,
    "agents.${}": SWITCHES,
    "agents.${}_hint": SWITCHES,
    "agents.note.${}": ["chatgpt", "gemini", "open"],
    "agents.command.${}": ["missing", "old", "ready"],
    "agents.problem.${}": ["damaged", "newer", "unreadable"],
    "agents.tool.${}": TOOLS,
    "agents.outcome.${}": Object.keys(OUTCOMES),
    "nav.${}": SEARCH_PAGES.map(({ view }) => view),
    "updates.${}": ["current", "available", "dev"],
    "signin.${}": SIGN_IN_POLICIES,
    "signin.${}_risk": SIGN_IN_POLICIES,
    "theme.${}": THEMES,
    "traffic.code.${}": ["success", "redirect", "client", "server", "other"], // lib/traffic.ts CodeClass
    "health.reason.${}": ["stale", "executor-unreachable", "chain-not-valid", "no-verify"], // lib/health.ts HealthReason
  };

  const found = new Set<string>();
  for (const file of await sourceFiles(rendererDir)) {
    const src = await readFile(file, "utf8");
    for (const m of src.matchAll(/\bt\(\s*`([^`]*)`/g)) {
      if (m[1]!.includes("${")) found.add(m[1]!.replace(/\$\{[^}]*\}/g, "${}"));
    }
  }

  assert.deepEqual([...found].filter((p) => !(p in families)).sort(), [], "ailesi tanımlanmamış şablonlu t(`…`) çağrısı");
  assert.deepEqual(Object.keys(families).filter((p) => !found.has(p)).sort(), [], "kaynakta artık olmayan aile");

  const en = await dict("en");
  const tr = await dict("tr");
  for (const [pattern, members] of Object.entries(families)) {
    assert.ok(members.length > 0, `${pattern}: üye çıkarılamadı`);
    for (const member of members) {
      const key = pattern.replace("${}", member);
      assert.ok(key in en, `en.json'da yok: ${key}`);
      assert.ok(key in tr, `tr.json'da yok: ${key}`);
    }
  }
});
