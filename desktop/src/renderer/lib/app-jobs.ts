/** Dağıtım komutları (K-201) ve uygulama dosyaları (K-203) için konsola yazılan satırlar. */

export type When = "pre" | "post";

/** Konsol satırı 4096 bayt (internal/console/line.go); kalanı bayrak ve uygulama adı. */
export const MAX_COMMAND = 3800;

// Uygulama adı bayrak ya da ikinci sözcük olamaz.
const appId = (id: string) => {
  if (!/^[a-z0-9][a-z0-9-]*$/.test(id)) throw new Error("invalid app");
  return id;
};

/** Konsolun ayrıştırıcısı ters bölü tanımaz; tırnaklar yan yana gelince birleşir. */
export function quoteWord(word: string): string {
  if (/^[\w./:=@%+,-]+$/.test(word)) return word;
  if (!word.includes("'")) return `'${word}'`;
  return word.includes('"') ? `'${word.replaceAll("'", `'"'"'`)}'` : `"${word}"`;
}

/** Kaydedilebilir komut mu: tek satır, boş değil, konsola sığar. */
export function validCommand(command: string): boolean {
  return command.trim() !== "" && !/[\p{Cc}\p{Cf}\u2028\u2029]/u.test(command) && new TextEncoder().encode(quoteWord(command)).length <= MAX_COMMAND;
}

/** Boş komut, kayıtlı komutu kaldırır. */
export function deployCommandLine(id: string, when: When, command: string): string {
  if (command !== "" && !validCommand(command)) throw new Error("invalid command");
  return `app update -${when}-deploy${command === "" ? "=" : ` ${quoteWord(command)}`} ${appId(id)}`;
}

/** Uyutma seçenekleri, dakika; sunucu 5 dakika ile 7 gün arasını kabul eder. */
export const SLEEP_MINUTES = [0, 15, 30, 60, 240, 1440];

export function sleepLine(id: string, minutes: number): string {
  if (!Number.isInteger(minutes) || (minutes !== 0 && (minutes < 5 || minutes > 10080))) throw new Error("invalid sleep time");
  return `app update -sleep-after ${minutes === 0 ? "0" : `${minutes}m`} ${appId(id)}`;
}

/** Bir ziyaretçinin dakikadaki istek sınırı (K-210); sunucu 30 ile 100000 arasını kabul eder, 0 sınırsızdır. */
export const REQUEST_LIMITS = [0, 60, 120, 300, 600, 1200];

export function limitLine(id: string, perMinute: number): string {
  if (!Number.isInteger(perMinute) || (perMinute !== 0 && (perMinute < 30 || perMinute > 100_000))) throw new Error("invalid request limit");
  return `app update -rate-limit ${perMinute} ${appId(id)}`;
}

/** Eski sürümlerin konteynerleri; `check` yalnız neyin silineceğini yazdırır. */
export function pruneLine(id: string, check: boolean): string {
  return `prune ${check ? "-dry-run " : ""}${appId(id)}`;
}

/** Kadran'ın kendi yedeği (K-211): komut yolu değil dosya adını alır. */
export function backupRestoreLine(path: string): string | null {
  const name = path.slice(path.lastIndexOf("/") + 1);
  return /^kadran-\d{8}T\d{6}Z\.db$/.test(name) ? `backup restore ${name}` : null;
}

/** Silinmiş uygulamadan kalanlar (K-213); `null` hepsi. */
export function leftoversLine(id: string | null): string {
  return `leftovers remove ${id === null ? "-all" : appId(id)}`;
}

/** Uygulamayı bağlı servisleriyle kaldırma (K-221). Veri silinecekse son yedek alınmaz: o da silinecek. */
export function removeAppLine(id: string, data: "keep" | "delete"): string {
  return `app delete -live -services ${data === "delete" ? "-skip-backup " : ""}${appId(id)}`;
}

/** "Bütün verisiyle" kaldırma bitince sırası gelen komut; başka satırda null. */
export function afterRemoval(line: string): string | null {
  const id = /^app delete -live -services -skip-backup ([a-z0-9][a-z0-9-]*)$/.exec(line)?.[1];
  return id === undefined ? null : leftoversLine(id);
}

/** Kadran'ı sunucudan kaldırma (K-214); veri seçimi komutta açıkça yazar. */
export function uninstallLine(data: "keep" | "delete"): string {
  return `uninstall -${data}-data`;
}

export function filesLine(id: string, path: string): string {
  if (!path.startsWith("/")) throw new Error("invalid path");
  return `app files ${appId(id)} ${quoteWord(path)}`;
}
