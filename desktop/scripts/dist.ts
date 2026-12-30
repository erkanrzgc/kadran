/**
 * Masaüstü paketini üretir (imzasız, Windows, K-165):
 *
 *   dist/Kadran.exe                 tek ikili: Wails kabuğu + gömülü arayüz
 *   dist/kadran-cli.exe             `kadran` komutu; yayında KADRAN_CLI ile verilen dosyanın aynısı (K-212)
 *   dist/THIRD_PARTY_NOTICES.txt    scripts/notices.mjs + NSIS'in lisansı
 *   dist/Kadran-Setup.exe           hepsini kuran dosya (installer/kadran.nsi, K-173)
 *
 * Önce `npm run build` (arayüz out/renderer'a). Sürüm KADRAN_VERSION'dan
 * (scripts/package-release.sh; etiket o sırada henüz yok), yoksa CLI'ınkiyle
 * aynı: etiket + çalışma ağacı durumu (scripts/build-linux.sh).
 */

import { execFileSync } from "node:child_process";
import { appendFileSync, copyFileSync, existsSync, mkdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const desktop = resolve(here, "..");
const repo = resolve(desktop, "..");
const dist = join(desktop, "dist");
const exe = join(dist, "Kadran.exe");
const cli = join(dist, "kadran-cli.exe");
const notices = join(dist, "THIRD_PARTY_NOTICES.txt");
const setup = join(dist, "Kadran-Setup.exe");
/** go build'in kendiliğinden bağladığı kaynak nesnesi; depodaki sürümsüzdür. */
const syso = join(desktop, "rsrc_windows_amd64.syso");
/** Kurulum dosyası NSIS sürümüne göre değişir: çift derleme aynı çıksın diye sabit. */
const NSIS = "v3.13";
/** Bütçe (filo tasarımı; 20 Kasım 2026, kullanıcı: 22 MB, K-169): paket ≤ 22 MB. */
const MAX_BYTES = 22_000_000;

if (process.platform !== "win32") throw new Error("the desktop package is built on Windows only (K-165)");

const nsis = join(process.env["ProgramFiles(x86)"] ?? "C:\\Program Files (x86)", "NSIS");
const makensis = join(nsis, "makensis.exe");
const found = existsSync(makensis) ? execFileSync(makensis, ["/VERSION"], { encoding: "utf8" }).trim() : "none";
if (found !== NSIS) throw new Error(`NSIS ${NSIS} is needed, found ${found}: winget install --id NSIS.NSIS --exact --version ${NSIS.slice(1)}`);

const git = (...args: string[]) => execFileSync("git", args, { cwd: repo, encoding: "utf8" }).trim();
const version = process.env.KADRAN_VERSION || git("describe", "--tags", "--always", "--dirty");
const commit = git("rev-parse", "HEAD").slice(0, 12);
// Modül yolu go.mod'dan: yanlış bir -X yolu HATASIZ yok sayılır ve ikili "dev" der (K-130).
const mod = execFileSync("go", ["list", "-m"], { cwd: repo, encoding: "utf8" }).trim();
const stampFlags = `-s -w -X ${mod}/internal/version.Version=${version} -X ${mod}/internal/version.Commit=${commit}`;
const ldflags = `-H windowsgui ${stampFlags}`;
const target = { ...process.env, CGO_ENABLED: "0", GOOS: "windows", GOARCH: "amd64" };

mkdirSync(dist, { recursive: true });
// Sürümlü kaynak nesnesi yalnız derleme süresince yerinde: `-overlay` .syso'yu
// değiştirmiyor (ölçüldü, K-173). Bu geçici değişiklik ikiliye
// vcs.modified=true yazmasın diye -buildvcs=false; commit ldflags'te.
const plain = readFileSync(syso);
let numeric: string;
try {
  numeric = execFileSync("go", ["run", "./internal/winres/stamp", version, syso], { cwd: desktop, encoding: "utf8" }).trim();
  execFileSync("go", ["build", "-tags", "desktop,production", "-trimpath", "-buildvcs=false", "-ldflags", ldflags, "-o", exe, "."], {
    cwd: desktop,
    stdio: "inherit",
    env: target,
  });
} finally {
  writeFileSync(syso, plain);
}

// Yayındaki komut sunucu paketlerinin özetini taşır (scripts/package-release.sh); buradaki yalnız denemeler içindir.
if (process.env.KADRAN_CLI) copyFileSync(process.env.KADRAN_CLI, cli);
else execFileSync("go", ["build", "-trimpath", "-ldflags", stampFlags, "-o", cli, "./cmd/kadran"], { cwd: repo, stdio: "inherit", env: target });

// Damga ölçülür, varsayılmaz: ikili sürüm metnini taşımalı. -X yolu
// tutmasaydı metin hiç girmez, arayüz "KΛDRΛN dev" gösterirdi.
for (const file of [exe, cli]) {
  const binary = readFileSync(file);
  for (const stamp of [version, commit]) {
    if (!binary.includes(Buffer.from(stamp, "utf8"))) throw new Error(`${file} is not stamped with ${stamp}`);
  }
}
const size = statSync(exe).size;
if (size > MAX_BYTES) throw new Error(`the package is ${size} bytes, over the ${MAX_BYTES} budget`);
console.log(`Kadran.exe ${version} (${commit}), ${(size / 1e6).toFixed(1)} MB`);

execFileSync(process.execPath, [join(here, "notices.mjs"), notices], { stdio: "inherit" });
const rule = "=".repeat(72);
const nsisLicense = readFileSync(join(nsis, "COPYING"), "utf8").replaceAll("\r\n", "\n").trim();
appendFileSync(notices, `\n${rule}\n\nNSIS ${NSIS} (the setup program) — zlib/libpng, LZMA module CPL-1.0\n\n${nsisLicense}\n`);

execFileSync(makensis, [
  "/V2", "/WX", "/INPUTCHARSET", "UTF8",
  `/DSTAGE=${dist}`, `/DOUT=${setup}`, `/DVERSION=${version}`, `/DNUMERIC=${numeric}`,
  `/DSIZE_KB=${Math.ceil((size + statSync(notices).size) / 1024)}`,
  join(desktop, "installer", "kadran.nsi"),
], { stdio: "inherit" });
console.log(`Kadran-Setup.exe ${version} (${numeric}), ${(statSync(setup).size / 1e6).toFixed(1)} MB`);
