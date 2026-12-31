/**
 * Yazılan satırın ekranda görünen hâli: gizli değerler *** olur. Geçmişi ve
 * onay kutusunu Go yazar (internal/console/line.go, redact.go); blok başlığı
 * ise komut Go'dan dönmeden çizilir, o yüzden aynı kurallar burada da var.
 * İki taraf internal/console/testdata/redact.json ile birlikte sınanır.
 */

import { SIGN_IN_POLICIES, type SignInPolicy } from "./sign-in.ts";

const REDACTED = "***";
/** Go bu karakterlerden birini içeren satırı çalıştırmaz (guard.HasControlOrFormat). */
export const CONTROL = /[\p{Cc}\p{Cf}]/u;

/** Taze kod istenebilen komutlar ve düz kalan konum değeri sayısı; Go'daki codeCommands ile aynı. */
const CODE_COMMANDS: Record<string, number> = {
  "app auto-deploy": 2, "app update": 1, "app backup": 1, "app restore": 2, "app upgrade": 1,
  "app delete": 1, "backup create": 0, "github connect": 0, "github disconnect": 0,
  "db backup": 1, "db delete": 1, "db restore": 2, "db upgrade": 1,
  "redis backup": 1, "redis delete": 1, "redis restore": 2, "redis upgrade": 1,
};
// Aşağıdakiler Go'daki codeShape, appName, codeFlag, commonValue ve updateValue ile aynı.
const CODE_SHAPE = /^([0-9 ]+|[A-Za-z0-9]{5}-?[A-Za-z0-9]{5})$/;
const APP_NAME = /^[a-z][a-z0-9-]{0,31}$/;
const CODE_FLAG = /^--?[a-z-]*(code|recovery|totp|otp)[a-z-]*$/i;
const COMMON_VALUE = /^--?(s|timeout)$/;
const UPDATE_VALUE = /^--?(branch|build-type|domain|env|env-rm|error-text|error-title|health-path|image|maintenance-text|maintenance-title|post-deploy|pre-deploy|preview-domain|preview-env|preview-env-rm|previews|rate-limit|redirect|redirect-rm|replicas|sleep-after|start|start-seconds|user|volume|volume-rm)$/;
/** Go'daki maskedFlags. */
const MASKED_FLAG = /^--?(env|build-arg|preview-env|pre-deploy|post-deploy|start)$/;
/** Go'daki wholeFlags: değerin tümü gizlenir, boş değer görünür kalır. */
const WHOLE_FLAG = /^--?(pre-deploy|post-deploy|start)$/;

/**
 * Go'daki ParseLine gibi böler: yalnız boşlukta, tırnaklar düşer, ters bölü
 * yoktur. Go'nun reddedeceği satır (kapanmamış tırnak, kabuk işleci) da
 * bölünür: ekranda yine görünür.
 */
export function splitWords(line: string): string[] {
  const words: string[] = [];
  let word: string | null = null;
  let quote = "";
  for (const c of line) {
    if (quote !== "") {
      if (c === quote) quote = "";
      else word += c;
    } else if (c === '"' || c === "'") {
      quote = c;
      word ??= "";
    } else if (c === " ") {
      if (word !== null) words.push(word);
      word = null;
    } else word = (word ?? "") + c;
  }
  return word === null ? words : [...words, word];
}

/** İlk "=" işaretinden böler; yoksa değer null. */
function cut(word: string): [name: string, value: string | null] {
  const at = word.indexOf("=");
  return at < 0 ? [word, null] : [word.slice(0, at), word.slice(at + 1)];
}

function maskTypedCodes(args: readonly string[], start: number): string[] {
  const out = [...args];
  const command = `${args[start]} ${args[start + 1]}`;
  let plain = CODE_COMMANDS[command];
  if (plain === undefined) return out;
  let first = plain > 0;
  for (let i = start + 2; i < args.length; i++) {
    const word = args[i]!;
    const [name, value] = cut(word);
    if (COMMON_VALUE.test(name) || (command === "app update" && UPDATE_VALUE.test(name))) {
      if (value === null) i++;
      continue;
    }
    const isCode = CODE_SHAPE.test(word);
    if (isCode && CODE_FLAG.test(args[i - 1]!)) out[i] = REDACTED;
    else if (word.startsWith("-")) {
      // Tek karakter kod olamaz: `-www=1` olduğu gibi kalır.
      if (value !== null && value.length > 1 && CODE_SHAPE.test(value)) out[i] = `${name}=${REDACTED}`;
    } else if (command === "app auto-deploy" && plain === 2) {
      if (isCode) out[i] = REDACTED;
      plain--;
    } else if (plain > 0) {
      if (first && isCode && !APP_NAME.test(word)) out[i] = REDACTED;
      first = false;
      plain--;
    } else if (isCode) out[i] = REDACTED;
  }
  return out;
}

const CLOUDFLARE_COMMANDS = ["connect", "status", "disconnect"];

/** login, session ve totp'a yazılan her değer sırdır; öbür komutlarda yalnız koda benzeyen. */
function maskPositionals(args: readonly string[]): string[] {
  let start = 0;
  while (args[start] === "kadran") start++;
  const head = args[start];
  if (head === "cloudflare") {
    const first = start + (CLOUDFLARE_COMMANDS.includes(args[start + 1] ?? "") ? 2 : 1);
    return args.map((word, i) => i < first ? word : REDACTED);
  }
  if (head !== "login" && head !== "session" && head !== "totp") return maskTypedCodes(args, start);
  let from = start + (head === "login" ? 1 : 2);
  if (head === "session" && SIGN_IN_POLICIES.includes(args[from] as SignInPolicy)) from++;
  return args.map((word, i) => {
    if (i < from) return word;
    const [name, value] = cut(word);
    if (!word.startsWith("-")) return REDACTED;
    return value === null ? word : `${name}=${REDACTED}`;
  });
}

function maskValue(flag: string, value: string): string {
  if (WHOLE_FLAG.test(flag)) return value === "" ? "" : REDACTED;
  const [key, rest] = cut(value);
  return rest === null ? REDACTED : `${key}=${REDACTED}`;
}

/** Bayrağın ardındaki sözcük ne olursa olsun onun değeridir. */
function maskFlagValues(args: readonly string[]): string[] {
  const out = [...args];
  for (let i = 0; i < out.length; i++) {
    const [name, value] = cut(out[i]!);
    if (!MASKED_FLAG.test(name)) continue;
    if (value !== null) out[i] = `${name}=${maskValue(name, value)}`;
    else if (i + 1 < out.length) {
      i++;
      out[i] = maskValue(name, out[i]!);
    }
  }
  return out;
}

const maskWords = (args: readonly string[]): string[] => maskFlagValues(maskPositionals(args));

/** Go'daki withoutServerFlags: -s bayrakları çıkarılmış satır ve kalan sözcüklerin asıl yeri. */
function withoutServerFlags(args: readonly string[]): { word: string; at: number }[] {
  const rest: { word: string; at: number }[] = [];
  for (let at = 0; at < args.length; at++) {
    const word = args[at]!;
    if (/^--?s$/.test(word) && at + 1 < args.length) at++;
    else if (!/^--?s=/.test(word)) rest.push({ word, at });
  }
  return rest;
}

function quoted(word: string): string {
  return word !== "" && !/[ \t"']/.test(word) ? word : `"${word.replace(/[\\"]/g, "\\$&")}"`;
}

/** Gizlenecek bir şey yoksa satır yazıldığı gibi döner. */
export function maskSecretWords(line: string): string {
  const control = line.search(CONTROL);
  // Go bu satırı reddeder; sözcüklerin nerede bittiği belirsiz, gerisi gösterilmez.
  if (control >= 0) return `${maskSecretWords(line.slice(0, control))} ${REDACTED}`;
  const words = splitWords(line);
  const masked = maskWords(words);
  // Go -s bayrağını satırın her yerinden söker: iki okumadan birinin gizlediği gizli kalır.
  const rest = withoutServerFlags(words);
  maskWords(rest.map((r) => r.word)).forEach((word, i) => {
    const { word: typed, at } = rest[i]!;
    if (word !== typed) masked[at] = word;
  });
  return masked.every((word, i) => word === words[i]) ? line : masked.map(quoted).join(" ");
}

export function hasSecret(line: string): boolean {
  return maskSecretWords(line) !== line;
}
