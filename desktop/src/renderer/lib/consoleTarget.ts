/**
 * Konsolun hedef sunucusu (saf, değişmez). GUI bağlantısından bağımsızdır:
 * oturumu düşmüş sunucuda GUI bağlanamasa da konsol `use` ile o sunucuya geçer
 * ve `login` çalıştırabilir. Arayüz güvenilmezdir (K-165): burada yalnız hangi
 * adın istemde görüneceği seçilir; kabul kararı Go'dadır.
 *
 * Çalışma sürerken gelen değişiklik `pending`'e yazılır, çalışma bitince
 * uygulanır: komut başladığı sunucuda biter.
 */

export type TargetEvent = { kind: "gui"; server: string | null } | { kind: "use"; server: string } | { kind: "done" };

export interface ConsoleTarget {
  /** Konsolun sunucusu; yoksa boş. */
  server: string;
  /** Çalışma bitince geçilecek sunucu. */
  pending: string | null;
  running: boolean;
}

function change(t: ConsoleTarget, server: string): ConsoleTarget {
  return t.running ? { ...t, pending: server } : { ...t, server, pending: null };
}

export function nextTarget(t: ConsoleTarget, e: TargetEvent): ConsoleTarget {
  switch (e.kind) {
    case "gui":
      // Liste ekranına dönmek konsolun sunucusunu silmez.
      return e.server === null ? t : change(t, e.server);
    case "use":
      return change(t, e.server);
    case "done":
      return { server: t.pending ?? t.server, pending: null, running: false };
  }
}

/** Çalışma başladı ya da bitti (bitiş `done` gibi bekleyeni uygular). */
export function setRunning(t: ConsoleTarget, running: boolean): ConsoleTarget {
  return running ? (t.running ? t : { ...t, running: true }) : nextTarget(t, { kind: "done" });
}

/** Satırın sözcükleri, `kadran` ön eki ve `-s <ad>` olmadan. Konsol tırnaklı yazılanı da aynı komut sayar (line.go). */
function commandWords(line: string): string[] {
  const words = line.replace(/["']/g, "").replace(/\s--?s(=|\s+)\S+/g, "").trim().split(/\s+/);
  return words[0] === "kadran" ? words.slice(1) : words;
}

/** Satır `login` mi (yalnız görünüm: başarıdan sonra GUI yeniden bağlanmayı dener). */
export function isLoginLine(line: string): boolean {
  const words = commandWords(line);
  return words[0] === "login";
}

/** Satır giriş ayarını değiştirebilir mi: elle yazılsa da Sign-in kartı yeniden okunur. */
export function isSignInLine(line: string): boolean {
  const words = commandWords(line);
  return (words[0] === "session" && words[1] === "policy") || (words[0] === "totp" && ["enable", "disable", "reset"].includes(words[1] ?? ""));
}

/** Satır oturumu açıp kapatabilir mi: canlı trafik baştan okunur. */
export function isSessionLine(line: string): boolean {
  const words = commandWords(line);
  return words[0] === "login" || words[0] === "logout" || isSignInLine(line);
}

/** Satır GitHub, GitLab ya da Cloudflare bağlantısını değiştirebilir mi: Integrations ve sunucunun GitHub sayfası yeniden okunur. */
export function isConnectionLine(line: string): boolean {
  const words = commandWords(line);
  return ["github", "gitlab", "cloudflare"].includes(words[0] ?? "") && words[1] !== "status";
}

/** Satır güvenlik durumunu değiştirebilir mi: sunucuların `status` yanıtı yeniden okunur. */
export function isSecurityLine(line: string): boolean {
  return commandWords(line)[0] === "security";
}

/** Sunucu başına sayaç: bir sunucuda biten komut öbürünün yarım formunu silmesin. */
export function bump(counts: Record<string, number>, server: string): Record<string, number> {
  return { ...counts, [server]: (counts[server] ?? 0) + 1 };
}

interface DraftState {
  busy: boolean;
  held: boolean;
  awaitingInput: boolean;
  line: string;
  draft: string;
  prepared?: string;
}

export function prepareLine(server: string, line: string, state: DraftState) {
  const untouched = [state.line, state.draft].every((text) => text === "" || text === state.prepared);
  if (state.busy || state.held || state.awaitingInput || !untouched) return null;
  return { server, line };
}
