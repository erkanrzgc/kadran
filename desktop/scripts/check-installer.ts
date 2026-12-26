/**
 * Kurulum dosyasını GERÇEKTEN kurar, günceller ve kaldırır (K-173).
 * Kullanıcının hesabına yazar; bu yüzden Kadran kurulu bir makinede başlamaz.
 * Uygulamayı açmaz.
 *
 * Kullanım (desktop/ içinde, önce `npm run dist`): node scripts/check-installer.ts
 */

import assert from "node:assert/strict";
import { execFileSync, spawn, spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { copyFileSync, existsSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { setTimeout as sleep } from "node:timers/promises";
import { fileURLToPath } from "node:url";

if (process.platform !== "win32") throw new Error("the installer runs on Windows only");
const env = (name: string): string => {
  const value = process.env[name];
  if (!value) throw new Error(`${name} is not set`);
  return value;
};

const dist = resolve(dirname(fileURLToPath(import.meta.url)), "..", "dist");
const setup = join(dist, "Kadran-Setup.exe");
const programs = join(env("LOCALAPPDATA"), "Programs");
const dir = join(programs, "KadranDesktop");
const exe = join(dir, "Kadran.exe");
const uninstaller = join(dir, "Uninstall.exe");
const shortcut = join(env("APPDATA"), "Microsoft", "Windows", "Start Menu", "Programs", "Kadran.lnk");
const key = String.raw`HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\KadranDesktop`;
const RUNNING = 2;

const hash = (path: string) => createHash("sha256").update(readFileSync(path)).digest("hex");
const listing = (path: string) => (existsSync(path) ? readdirSync(path).sort() : null);
const run = (file: string, ...args: string[]) => {
  const r = spawnSync(file, args, { timeout: 60_000, windowsVerbatimArguments: true });
  if (r.error) throw r.error;
  return r.status;
};
const registry = (): Record<string, string> | null => {
  const r = spawnSync("reg", ["query", key], { encoding: "utf8" });
  if (r.status !== 0) return null;
  return Object.fromEntries([...r.stdout.matchAll(/^ {4}(\S+) +REG_\w+ +(.*?)\r?$/gm)].map((m) => [m[1], m[2]]));
};
const properties = (path: string): { ProductName: string; ProductVersion: string; FileVersionRaw: string } =>
  JSON.parse(execFileSync("powershell", ["-NoProfile", "-Command",
    "$v=(Get-Item -LiteralPath $env:KADRAN_FILE).VersionInfo; @{ProductName=$v.ProductName; ProductVersion=$v.ProductVersion; FileVersionRaw=\"$($v.FileVersionRaw)\"} | ConvertTo-Json -Compress",
  ], { encoding: "utf8", env: { ...process.env, KADRAN_FILE: path } }));

const step = (name: string) => console.log(`✓ ${name}`);

assert.ok(existsSync(setup), "dist/Kadran-Setup.exe is missing: run `npm run dist` first");
for (const [what, present] of [[dir, existsSync(dir)], [shortcut, existsSync(shortcut)], [key, registry() !== null]] as const) {
  assert.ok(!present, `Kadran looks installed already (${what}); this check would change it`);
}
const cli = join(programs, "kadran");
const cliBefore = listing(cli);
const packaged = hash(join(dist, "Kadran.exe"));

try {
  assert.equal(run(setup, "/S"), 0);
  assert.deepEqual(listing(dir), ["Kadran.exe", "THIRD_PARTY_NOTICES.txt", "Uninstall.exe"]);
  assert.equal(hash(exe), packaged);
  assert.ok(existsSync(shortcut), "no Start menu shortcut");
  const about = properties(exe);
  const reg = registry();
  assert.equal(reg?.DisplayName, "Kadran");
  assert.equal(reg?.InstallLocation, dir);
  assert.equal(reg?.QuietUninstallString, `"${uninstaller}" /S`);
  assert.equal(reg?.DisplayVersion, about.ProductVersion);
  step("fresh install");

  assert.equal(about.ProductName, "Kadran");
  assert.notEqual(about.ProductVersion, "");
  assert.deepEqual(properties(setup), about, "the setup and the app carry different versions");
  step(`file properties (${about.ProductVersion}, ${about.FileVersionRaw})`);

  // Çalışan uygulamanın yerine gerçekten çalışan bir süreç: node'un kopyası.
  copyFileSync(process.execPath, exe);
  const other = hash(exe);
  const child = spawn(exe, ["-e", "console.log('up'); setInterval(() => {}, 1000)"], { stdio: ["ignore", "pipe", "ignore"] });
  try {
    await new Promise((ok, fail) => { child.stdout.once("data", ok); child.once("error", fail); child.once("exit", fail); });
    assert.equal(run(setup, "/S"), RUNNING, "install over a running app");
    assert.equal(hash(exe), other, "the running app was replaced");
    // `_?=` kaldırıcıyı yerinde koşturur; yoksa kopyası çalışır ve çıkış kodu görünmez.
    assert.equal(run(uninstaller, "/S", `_?=${dir}`), RUNNING, "uninstall a running app");
    assert.deepEqual(listing(dir), ["Kadran.exe", "THIRD_PARTY_NOTICES.txt", "Uninstall.exe"]);
    assert.ok(registry() && existsSync(shortcut), "a refused uninstall removed something");
  } finally {
    const gone = new Promise((ok) => child.once("exit", ok));
    if (child.exitCode === null && child.kill()) await gone;
  }
  step("a running app is left alone");

  assert.equal(run(setup, "/S"), 0);
  assert.equal(hash(exe), packaged, "the update did not replace the app");
  assert.deepEqual(listing(dir), ["Kadran.exe", "THIRD_PARTY_NOTICES.txt", "Uninstall.exe"]);
  step("update");

  const mine = join(dir, "mine.txt");
  writeFileSync(mine, "keep");
  rmSync(exe); // elle silinmiş uygulama kaldırmayı durdurmamalı
  assert.equal(run(uninstaller, "/S"), 0);
  for (let i = 0; i < 40 && (existsSync(uninstaller) || registry()); i++) await sleep(250);
  assert.deepEqual(listing(dir), ["mine.txt"]);
  assert.equal(registry(), null);
  assert.ok(!existsSync(shortcut), "the shortcut is still there");
  assert.deepEqual(listing(cli), cliBefore, "the CLI directory changed");
  step("uninstall");
} finally {
  // Bu denetimin kurduğu her şey; başta hiçbiri olmadığı doğrulandı.
  rmSync(dir, { recursive: true, force: true, maxRetries: 5, retryDelay: 300 });
  rmSync(shortcut, { force: true });
  if (registry()) execFileSync("reg", ["delete", key, "/f"], { stdio: "ignore" });
}
