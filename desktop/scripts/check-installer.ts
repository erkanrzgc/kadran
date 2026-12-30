/**
 * Kurulum dosyasını GERÇEKTEN kurar, günceller ve kaldırır (K-173).
 * Kullanıcının hesabına yazar; bu yüzden Kadran kurulu bir makinede başlamaz.
 * Uygulamayı açmaz. Path denemesi gerçek Path'e değil bir deneme anahtarına yazar.
 *
 * Kullanım (desktop/ içinde, önce `npm run dist`): node scripts/check-installer.ts [kurulum dosyası]
 */

import assert from "node:assert/strict";
import { execFileSync, spawn, spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { copyFileSync, existsSync, mkdirSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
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
const setup = resolve(process.argv[2] ?? join(dist, "Kadran-Setup.exe"));
const programs = join(env("LOCALAPPDATA"), "Programs");
const dir = join(programs, "KadranDesktop");
const exe = join(dir, "Kadran.exe");
const uninstaller = join(dir, "Uninstall.exe");
const shortcut = join(env("APPDATA"), "Microsoft", "Windows", "Start Menu", "Programs", "Kadran.lnk");
const key = String.raw`HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\KadranDesktop`;
const desktopShortcut = join(execFileSync("powershell", ["-NoProfile", "-Command", "[Environment]::GetFolderPath('Desktop')"], { encoding: "utf8" }).trim(), "Kadran.lnk");
const REFUSED = 2;
const pathKey = String.raw`HKCU\Software\KadranInstallerCheck`;
const testEnv = { ...process.env, KADRAN_PATH_KEY: pathKey.replace("HKCU", "HKCU:") };

const hash = (path: string) => createHash("sha256").update(readFileSync(path)).digest("hex");
const listing = (path: string) => (existsSync(path) ? readdirSync(path).sort() : null);
const run = (file: string, ...args: string[]) => {
  const r = spawnSync(file, args, { timeout: 60_000, windowsVerbatimArguments: true, env: testEnv });
  if (r.error) throw r.error;
  return r.status;
};
const registry = (): Record<string, string> | null => {
  const r = spawnSync("reg", ["query", key], { encoding: "utf8" });
  if (r.status !== 0) return null;
  return Object.fromEntries([...r.stdout.matchAll(/^ {4}(\S+) +REG_\w+ +(.*?)\r?$/gm)].map((m) => [m[1], m[2]]));
};
const userPath = (): string => /^ {4}Path +REG_\w+ +(.*?)\r?$/m.exec(spawnSync("reg", ["query", pathKey, "/v", "Path"], { encoding: "utf8" }).stdout)?.[1] ?? "";
const properties = (path: string): { ProductName: string; ProductVersion: string; FileVersionRaw: string } =>
  JSON.parse(execFileSync("powershell", ["-NoProfile", "-Command",
    "$v=(Get-Item -LiteralPath $env:KADRAN_FILE).VersionInfo; @{ProductName=$v.ProductName; ProductVersion=$v.ProductVersion; FileVersionRaw=\"$($v.FileVersionRaw)\"} | ConvertTo-Json -Compress",
  ], { encoding: "utf8", env: { ...process.env, KADRAN_FILE: path } }));

const step = (name: string) => console.log(`✓ ${name}`);

assert.ok(existsSync(setup), "dist/Kadran-Setup.exe is missing: run `npm run dist` first");
for (const [what, present] of [[dir, existsSync(dir)], [shortcut, existsSync(shortcut)], [desktopShortcut, existsSync(desktopShortcut)], [key, registry() !== null]] as const) {
  assert.ok(!present, `Kadran looks installed already (${what}); this check would change it`);
}
const cli = join(programs, "kadran");
const cliBefore = listing(cli);
const packaged = hash(join(dist, "Kadran.exe"));
const packagedCli = hash(join(dist, "kadran-cli.exe"));

/** Çalışan bir .exe: node'un kopyası. */
async function whileRunning(file: string, work: () => void) {
  const child = spawn(file, ["-e", "console.log('up'); setInterval(() => {}, 1000)"], { stdio: ["ignore", "pipe", "ignore"] });
  try {
    await new Promise((ok, fail) => { child.stdout.once("data", ok); child.once("error", fail); child.once("exit", fail); });
    work();
  } finally {
    const gone = new Promise((ok) => child.once("exit", ok));
    if (child.exitCode === null && child.kill()) await gone;
  }
}

/** Komut ve masaüstü kısayolu (K-212); uygulama kurulu ve ikisi de seçilmemişken başlar. */
async function extras() {
  const command = join(cli, "kadran.exe");
  const installed = () => {
    assert.deepEqual(listing(cli), ["kadran.exe"]);
    assert.equal(hash(command), packagedCli);
    assert.equal(userPath(), cli);
    assert.ok(existsSync(desktopShortcut), "no desktop shortcut");
  };
  assert.equal(run(setup, "/S", "/CLI=1", "/DESKTOP=1"), 0);
  installed();
  assert.match(execFileSync(command, ["version"], { encoding: "utf8" }), new RegExp(registry()?.DisplayVersion?.replaceAll(".", "\\.") ?? "-"));
  // Sonraki güncelleme seçimi hatırlar ve çalışan komutu da yeniler.
  copyFileSync(process.execPath, command);
  await whileRunning(command, () => {
    assert.equal(run(setup, "/S"), 0, "update while the command is in use");
    assert.equal(hash(command), packagedCli, "the command in use was not updated");
  });
  assert.equal(run(setup, "/S"), 0);
  installed();
  step("the command, its Path entry and the desktop shortcut");

  assert.equal(run(setup, "/S", "/CLI=0", "/DESKTOP=0"), 0);
  assert.equal(listing(cli), null, "the command stayed");
  assert.equal(userPath(), "");
  assert.ok(!existsSync(desktopShortcut), "the desktop shortcut stayed");
  step("the extras are removed when they are not chosen");

  // Başkasının koyduğu komut güncellenir ama kaldırılmaz.
  mkdirSync(cli);
  writeFileSync(command, "old");
  assert.equal(run(setup, "/S", "/CLI=1"), 0);
  assert.equal(hash(command), packagedCli);
  assert.equal(run(setup, "/S", "/CLI=0"), 0);
  assert.deepEqual(listing(cli), ["kadran.exe"], "a command installed by hand was removed");
  rmSync(cli, { recursive: true });
  step("a command installed before is only updated");

  // Kaldırma ikisini de alır; uygulama sonraki adımlar için geri kurulur.
  assert.equal(run(setup, "/S", "/CLI=1", "/DESKTOP=1"), 0);
  assert.equal(run(uninstaller, "/S", `_?=${dir}`), 0);
  assert.equal(listing(cli), null, "uninstall left the command");
  assert.equal(userPath(), "");
  assert.ok(!existsSync(desktopShortcut), "uninstall left the desktop shortcut");
  assert.equal(run(setup, "/S"), 0);
  step("uninstall removes the extras");
}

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
  assert.deepEqual(listing(cli), cliBefore, "a silent install put the command in place unasked");
  assert.ok(!existsSync(desktopShortcut), "a silent install put a shortcut on the desktop unasked");
  assert.equal(reg?.Cli ?? reg?.DesktopShortcut, undefined, "a choice nobody made was recorded");
  step("fresh install");

  assert.equal(about.ProductName, "Kadran");
  assert.notEqual(about.ProductVersion, "");
  const release = /^v(\d+\.\d+\.\d+)(-|$)/.exec(about.ProductVersion)?.[1];
  assert.equal(about.FileVersionRaw, release ? `${release}.0` : "0.0.0.0");
  assert.deepEqual(properties(setup), about, "the setup and the app carry different versions");
  step(`file properties (${about.ProductVersion}, ${about.FileVersionRaw})`);

  // Çalışan uygulamanın yerine gerçekten çalışan bir süreç: node'un kopyası.
  copyFileSync(process.execPath, exe);
  const other = hash(exe);
  await whileRunning(exe, () => {
    assert.equal(run(setup, "/S"), REFUSED, "install over a running app");
    assert.equal(hash(exe), other, "the running app was replaced");
    // `_?=` kaldırıcıyı yerinde koşturur; yoksa kopyası çalışır ve çıkış kodu görünmez.
    assert.equal(run(uninstaller, "/S", `_?=${dir}`), REFUSED, "uninstall a running app");
    assert.deepEqual(listing(dir), ["Kadran.exe", "THIRD_PARTY_NOTICES.txt", "Uninstall.exe"]);
    assert.ok(registry() && existsSync(shortcut), "a refused uninstall removed something");
  });
  step("a running app is left alone");

  // Yazılamayan her adım: dizin, dosyanın yerini tutar ve silinmez.
  for (const name of ["Kadran.exe.new", "Kadran.exe.old"]) {
    const block = join(dir, name);
    mkdirSync(block);
    assert.equal(run(setup, "/S"), REFUSED, `${name} cannot be written`);
    assert.equal(hash(exe), other, `a failed update (${name}) lost the installed app`);
    rmSync(block, { recursive: true });
  }
  step("a failed update keeps the installed app");

  // Koruma bozuksa gerçek CLI'ın üstüne yazardı: yalnız CLI'sız makinede (CI).
  if (cliBefore === null) {
    assert.equal(run(setup, "/S", `/D=${cli}`), REFUSED, "install into the CLI's directory");
    assert.equal(listing(cli), null, "the setup wrote into the CLI's directory");
    step("the CLI's directory is refused");
    await extras();
  } else console.log("- skipped: the CLI is installed here, its directory and the extras are not tried");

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
  rmSync(desktopShortcut, { force: true });
  if (cliBefore === null) rmSync(cli, { recursive: true, force: true, maxRetries: 5, retryDelay: 300 });
  spawnSync("reg", ["delete", pathKey, "/f"]);
  if (registry()) execFileSync("reg", ["delete", key, "/f"], { stdio: "ignore" });
}
