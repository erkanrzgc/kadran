import type { Profile } from "../bridge.ts";
import { updateAvailable } from "./fleet.ts";

const numbered = /^v?\d+\.\d+\.\d+/;

/** Denetimin sonucu; etiketsiz derleme ("dev") ne eski ne yeni sayılır. */
export function checkOutcome(installed: string, latest: string): "current" | "available" | "dev" {
  if (!numbered.test(installed)) return "dev";
  return updateAvailable(installed, latest) ? "available" : "current";
}

/** PowerShell'de tek parça; tipografik tek tırnaklar da ona göre tırnaktır, hepsi çiftlenir. */
export const quoted = (value: string): string => (/^[A-Za-z0-9][\w.@:-]*$/.test(value) ? value : `'${value.replace(/['‘’‚‛]/g, "$&$&")}'`);

/**
 * Kullanıcının terminalde (PowerShell) çalıştıracağı yükseltme satırı. Yönetici
 * hedefi kayıtlı değilse (masaüstünden eklenen sunucu) `-s` çalışmaz; satır
 * aynı makineye root ile bağlanır.
 */
export function upgradeCommand({ name, target, hasAdmin }: Pick<Profile, "name" | "target" | "hasAdmin">): string {
  return hasAdmin ? `kadran bootstrap -s ${quoted(name)}` : `kadran bootstrap ${quoted(`root@${target.slice(target.lastIndexOf("@") + 1)}`)}`;
}
