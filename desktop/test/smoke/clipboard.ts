/** Duman testinin GERÇEK Windows panosuyla işi: önceki metin saklanır, sonda geri yazılır. */

import { execFileSync } from "node:child_process";

/** Ekran kilitliyken Windows panoyu hiçbir programa açmaz. CI'da atlama yok: orada kilit de olmaz. */
export function clipboardLocked(): boolean {
  if (process.env["CI"]) return false;
  return execFileSync("tasklist", ["/FI", "IMAGENAME eq LogonUI.exe", "/NH"], { encoding: "utf8" }).includes("LogonUI.exe");
}

/** Windows panosunun düz metni; Copy düğmesinin gerçekten yazdığını görmek için. */
export function readClipboard(): string {
  return execFileSync("powershell", ["-NoProfile", "-Command", "Get-Clipboard"], { encoding: "utf8" }).replace(/\r?\n$/, "");
}

export function writeClipboard(value: string): void {
  execFileSync("powershell", ["-NoProfile", "-Command", "$input | Set-Clipboard"], { input: value });
}
