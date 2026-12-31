/**
 * check-installer.ts'in kurulum betiğini GERÇEKTEN koruduğunu ölçer (K-173):
 * her değişiklik denetimi kırmızıya çevirmeli. Kaynak dosyaya dokunmaz;
 * değiştirilmiş betiği yanına yazar, geçici bir kurulum dosyası derler.
 *
 * Kullanım (desktop/ içinde, önce `npm run dist`): node scripts/mutate-installer.ts
 */

import { spawnSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const desktop = resolve(here, "..");
const source = readFileSync(join(desktop, "installer", "kadran.nsi"), "utf8");
const mutant = join(desktop, "installer", "mutant.nsi");
const makensis = join(process.env["ProgramFiles(x86)"] ?? "C:\\Program Files (x86)", "NSIS", "makensis.exe");
const work = mkdtempSync(join(tmpdir(), "kadran-mutant-"));
const setup = join(work, "Kadran-Setup.exe");

// Sürüm, paketlenen ikilininkiyle aynı olmalı: denetim ikisini karşılaştırır.
const about = spawnSync("powershell", ["-NoProfile", "-Command",
  "$v=(Get-Item -LiteralPath $env:KADRAN_FILE).VersionInfo; \"$($v.ProductVersion)|$($v.FileVersionRaw)\"",
], { encoding: "utf8", env: { ...process.env, KADRAN_FILE: join(desktop, "dist", "Kadran.exe") } });
const [version, numeric] = about.stdout.trim().split("|");

/** Denetimin sonucu; derlenmeyen betik sahte bir "yakalandı" olurdu. */
function check(script: string): "green" | "red" | "broken" {
  writeFileSync(mutant, script.replace("SetCompressor /SOLID lzma", "SetCompress off"));
  // Ölçülen şey sıkıştırma değil; LZMA her mutantı saniyelerce uzatırdı.
  const built = spawnSync(makensis, ["/V1", "/INPUTCHARSET", "UTF8", `/DSTAGE=${join(desktop, "dist")}`, `/DOUT=${setup}`,
    `/DVERSION=${version}`, `/DNUMERIC=${numeric}`, "/DSIZE_KB=1", mutant]);
  if (built.status !== 0) return "broken";
  const run = spawnSync(process.execPath, [join(here, "check-installer.ts"), setup], { encoding: "utf8" });
  return run.status === 0 ? "green" : "red";
}

const UNINSTALL_GUARDS = /^Section Uninstall\n[^]*?Nothing was removed\."\n/m.exec(source)?.[0] ?? "";

// Kurulum dizinini değiştiren mutant YOK: geliştiricinin gerçek CLI'ının
// üstüne kurardı. O kuralı test/installer.test.ts metinden denetler.
const MUTANTS: [name: string, from: string, to: string][] = [
  ["çalışan uygulama denetlenmiyor", "    ${IfNot} ${Errors}\n      FileClose $0", "    ${If} 1 = 1\n      FileClose $0"],
  ["reddedilen kurulum 0 ile çıkıyor", "      SetErrorLevel ${EXIT_FAILED}\n      Quit\n    ${EndIf}\n  ${Loop}", "      SetErrorLevel 0\n      Quit\n    ${EndIf}\n  ${Loop}"],
  // İki koruma var (açma denemesi, silme sonucu); birini bozmak ötekine takılır.
  ["kaldırma çalışan uygulamayı denetlemiyor", UNINSTALL_GUARDS, 'Section Uninstall\n  Delete "$INSTDIR\\Kadran.exe"\n'],
  ["yazılamayan yeni ikili başarı sayılıyor", '  !insertmacro FAIL_IF_ERRORS "Could not write to $INSTDIR. Nothing was changed."\n', ""],
  ["eski ikili artık kalıyor", '  Delete "$INSTDIR\\Kadran.exe.old"\n  ClearErrors\n', "  ClearErrors\n"],
  ["kaldırma dizini bütünüyle siliyor", '  RMDir "$INSTDIR"', '  RMDir /r "$INSTDIR"'],
  ["kaldırma kısayolu bırakıyor", '  Delete "$SMPROGRAMS\\Kadran.lnk"\n', ""],
  ["kaldırma kaydı bırakıyor", '  DeleteRegKey HKCU "${KEY}"\n', ""],
  ["bildirim dosyası kurulmuyor", '  File "${STAGE}\\THIRD_PARTY_NOTICES.txt"\n', ""],
  ["komut Path'e eklenmiyor", '\'"${CLI}" path add\'', '\'"${CLI}" version\''],
  ["kaldırılan komut Path'te kalıyor", '\'"${CLI}" path remove\'', '\'"${CLI}" version\''],
  ["sessiz kurulum ekleri sorulmadan kuruyor", "        StrCpy $1 0\n", "        StrCpy $1 1\n"],
  ["başkasının komutu kurulumun sayılıyor", "      StrCpy $1 2\n", "      StrCpy $1 1\n"],
  ["seçilmeyen kısayol kalıyor", '  ${IfNot} ${SectionIsSelected} ${SecDesktop}\n    ${If} $1 == 1', '  ${IfNot} ${SectionIsSelected} ${SecDesktop}\n    ${If} $1 == 9'],
  ["kullanılan komut güncellenmiyor", '    Rename "${TARGET}" "${TARGET}.old"', '    Delete "${TARGET}"'],
  ["komutun eski hâli artık kalıyor", '      Delete "${TARGET}.old"\n      ClearErrors', "      ClearErrors"],
  ["sessiz kaldırma sessiz değil", "Uninstall.exe\" /S'", "Uninstall.exe\"'"],
];

let failed = false;
try {
  if (check(source) !== "green") throw new Error("the check is red on the real script: nothing was measured");
  for (const [name, from, to] of MUTANTS) {
    const matches = from ? source.split(from).length - 1 : 0;
    const result = matches === 1 ? check(source.replace(from, () => to)) : "broken";
    console.log(result === "red" ? `  caught: ${name}` : `  !! ${result === "green" ? "NOT CAUGHT" : `NOT MEASURED (${matches} matches)`}: ${name}`);
    failed ||= result !== "red";
  }
} finally {
  rmSync(mutant, { force: true });
  rmSync(work, { recursive: true, force: true });
}
process.exitCode = failed ? 1 : 0;
