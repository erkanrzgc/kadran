import { updateAvailable } from "./fleet.ts";

const numbered = /^v?\d+\.\d+\.\d+/;

/** Denetimin sonucu; etiketsiz derleme ("dev") ne eski ne yeni sayılır. */
export function checkOutcome(installed: string, latest: string): "current" | "available" | "dev" {
  if (!numbered.test(installed)) return "dev";
  return updateAvailable(installed, latest) ? "available" : "current";
}

/** Kullanıcının terminalde (PowerShell) çalıştıracağı yükseltme satırı; ad boşluk ya da $ taşıyabilir. */
export function upgradeCommand(server: string): string {
  const name = /^[A-Za-z0-9][\w.-]*$/.test(server) ? server : `'${server.replaceAll("'", "''")}'`;
  return `kadran bootstrap -s ${name}`;
}
