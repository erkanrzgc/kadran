/**
 * Yardım sayfasının çözüm kartları (K-224): ne görüyorsun, neden, ne yap.
 * Metinler i18n'de `fix.<id>.see|why|1..n`; burada adım sayısı, aranan sözler ve komut durur.
 */

import { searchText } from "./catalog.ts";
import type { GUIDES } from "./help.ts";

export interface Fix {
  id: string;
  steps: number;
  /** Ekranda görülen hata metni ve öteki adları; iki dilde de aranır. */
  words: string;
  /** Kullanıcının kendi terminalinde çalıştıracağı komut. */
  command?: string;
  guide?: (typeof GUIDES)[number]["topic"];
}

export const FIXES = [
  { id: "site_502", steps: 3, words: "502 503 504 bad gateway service unavailable port health" },
  { id: "site_down", steps: 3, words: "timeout timed out ERR_CONNECTION_REFUSED ERR_CONNECTION_TIMED_OUT 80 443 firewall", guide: "domains" },
  { id: "dns", steps: 3, words: "dns NXDOMAIN ERR_NAME_NOT_RESOLVED A record AAAA cloudflare domain", command: "kadran domain check example.com", guide: "domains" },
  { id: "certificate", steps: 3, words: "ssl tls https certificate ERR_CERT NET::ERR_CERT_AUTHORITY_INVALID let's encrypt", command: "kadran domain check example.com", guide: "domains" },
  { id: "slow", steps: 3, words: "slow timeout p95 10 seconds performance" },
  { id: "crashing", steps: 3, words: "crash restart exit code 137 out of memory OOM killed" },
  { id: "deploy_failed", steps: 3, words: "deploy build failed Dockerfile npm error health probe" },
  { id: "private_repo", steps: 3, words: "repository not found authentication private github gitlab token 404", guide: "private-git" },
  { id: "ssh", steps: 3, words: "ssh permission denied publickey could not connect connection refused key agent", guide: "desktop" },
  { id: "sign_in", steps: 2, words: "totp session expired kadran login code already used invalid", guide: "totp" },
  { id: "lost_phone", steps: 2, words: "totp phone recovery code authenticator lost", command: "kadran totp reset root@your-server", guide: "totp" },
  { id: "disk", steps: 3, words: "no space left on device ENOSPC disk full images leftovers", command: "kadran leftovers list root@your-server", guide: "operations" },
  { id: "executor", steps: 2, words: "executor unreachable kadran-exec kadran-sock", command: "kadran bootstrap root@your-server", guide: "operations" },
  { id: "old_server", steps: 2, words: "Unimplemented unknown method upgrade version", command: "kadran bootstrap root@your-server" },
] as const satisfies readonly Fix[];

export type FixId = (typeof FIXES)[number]["id"];

export const stepKeys = ({ id, steps }: Fix): string[] => Array.from({ length: steps }, (_, i) => `fix.${id}.${i + 1}`);

/** Aramadaki her söz kartta geçer; boş arama hepsini verir. */
export function searchFixes(text: string, t: (key: string) => string): Fix[] {
  if (text.trim() === "") return [...FIXES];
  return FIXES.filter((fix) => searchText([fix.words, t(`fix.${fix.id}.see`), t(`fix.${fix.id}.why`)], text));
}
