/**
 * Konsol oturumu (saf, değişmez): çalışma kimliği, istem kilidi, sunucu
 * kilidi ve gizli çıktı kartı. Arayüz güvenilmezdir (K-165): sınıflandırma,
 * onay, geçmiş ve kayıt Go'dadır; burada yalnız Go'nun olayları gösterilir.
 *
 * Bilinen zamanlama:
 * - Bir çalıştırmanın olayları consoleRun kimliği döndürmeden ÖNCE gelebilir:
 *   başlarken bilinmeyen kimlik geçerli çalışma sayılır, olay düşmez.
 * - Nadiren output olayı done'dan sonra gelir: kendi komutunun bloğuna eklenir
 *   (araya yeni komut girse de), istemi yeniden açmaz ve kilitlemez.
 *
 * Gizli değerler: kart içeriği yalnız `card` alanında yaşar; tampona, geçmişe
 * ya da başka bir alana yazılmaz. İstem girdisi (TOTP kodu olabilir) bu
 * katmana hiç girmez: answer() metin almaz.
 *
 * R17: kart onu üreten çalışmaya aittir (`cardRun`). Yalnız O çalışma sıfır
 * dışı biterse kart kapanır; başka bir çalışmanın bitişi ona dokunmaz.
 * Kaydedilmemiş kart açıkken yeni satır çalışmaz (canRun): tek gösterilen
 * kurtarma kodları ne sonraki bir hatayla silinir ne de yeni bir kartın
 * altında kalır.
 */

import { SIGN_IN_POLICIES, type SignInPolicy } from "./sign-in.ts";
import type { ConsoleEvent } from "../bridge.ts";
import { append, appendCommand, appendTo, emptyBuffer, endLine, finish, markStopped, type BufferState } from "./consoleBuffer.ts";

const FINISHED_KEPT = 8;

/** Bitmiş çalışma ve yankı satırı: gecikmiş olay yeni çalışma sanılmasın, çıktısı kendi bloğuna girsin. */
interface FinishedRun {
  readonly run: string;
  /** Ekran temizlendiyse null. */
  readonly line: number | null;
}

export interface ConsoleSession {
  readonly buffer: BufferState;
  /** consoleRun gönderildi, kimlik henüz dönmedi. */
  readonly starting: boolean;
  readonly run: string | null;
  /** Çalışmanın başladığı sunucu; istem bunu gösterir. */
  readonly runServer: string | null;
  /** Çalışmanın yankı satırının kimliği; bitiş işareti ona yazılır. */
  readonly echoLine: number | null;
  /** Çalışan satır root sınıfında mı (yalnız görünüm: istem `#` ve kırmızı). */
  readonly root: boolean;
  readonly finished: readonly FinishedRun[];
  /** Komut bir istem bekliyor (console:input). */
  readonly input: boolean;
  /** Gizli çıktı kartı; kapalıyken null (boş dize değil). */
  readonly card: string | null;
  /** Kartı üreten çalışmanın kimliği; kart kapalıyken null. */
  readonly cardRun: string | null;
  /** Panel acik mi. Kapaliyken gizli cikti karta girmez (yalniz not satiri). */
  readonly panelOpen: boolean;
}

export function initialSession(): ConsoleSession {
  return { buffer: emptyBuffer(), starting: false, run: null, runServer: null, echoLine: null, root: false, finished: [], input: false, card: null, cardRun: null, panelOpen: false };
}

/** Çalışma var ya da başlıyor: istem kilitli, sunucu sabit. */
export function isBusy(s: ConsoleSession): boolean {
  return s.starting || s.run !== null;
}

/**
 * Yeni satır çalışabilir mi: çalışma yok ve kaydedilmemiş gizli kart açık değil
 * (R17). Kart açıkken istem "önce kartı kapatın" der; Ctrl+` ve panelin
 * kapanması çalışır (panel kapanınca kart da kapanır).
 */
export function canRun(s: ConsoleSession): boolean {
  return !isBusy(s) && s.card === null;
}

/** İstemin gösterdiği sunucu: çalışırken başladığı sunucu, değilse seçili olan. */
export function promptServer(s: ConsoleSession, selected: string): string {
  return isBusy(s) && s.runServer !== null ? s.runServer : selected;
}

/**
 * Yalnız görünüm için: root sınıfındaki satır çalışırken istem `#` olur. Asıl
 * sınıflandırma Go'dadır (gate.go); burası yanılsa yalnız istemin rengi şaşar.
 */
export function isRootLine(line: string): boolean {
  const words = line.trim().split(/\s+/);
  if (words[0] === "kadran") words.shift();
  if (words[0] === "key") return ["list", "add", "remove"].includes(words[1] ?? "");
  return words[0] === "totp" && words[1] === "reset";
}

/** Taze kod istenebilen komutlar ve düz kalan konum değeri sayısı; Go'daki codeCommands ile aynı. */
const CODE_COMMANDS: Record<string, number> = {
  "app auto-deploy": 2, "app update": 1,
  "app delete": 1, "backup create": 0, "github connect": 0, "github disconnect": 0,
  "db backup": 1, "db delete": 1, "db restore": 2, "db upgrade": 1,
  "redis backup": 1, "redis delete": 1, "redis restore": 2, "redis upgrade": 1,
};
const CODE_SHAPE = /^["']?([0-9]+|[A-Za-z0-9]{5}-?[A-Za-z0-9]{5})["']?$/;

const APP_NAME = /^[a-z][a-z0-9-]{0,31}$/;
/** Bütün komutlarda değer alan bayraklar; Go'daki commonValue ile aynı. */
const COMMON_VALUE = /^--?(s|timeout)$/;
/** `app update`in değer alan bayrakları; değerleri kod değildir. Go'daki updateValue ile aynı. */
const UPDATE_VALUE = /^--?(branch|domain|env|env-rm|health-path|redirect|redirect-rm|replicas|volume|volume-rm)$/;
const CODE_FLAG = /^--?[a-z-]*(code|recovery|totp|otp)[a-z-]*$/i;

function maskTypedCodes(line: string, words: RegExpMatchArray[], at: number): string {
  const command = `${words[at]?.[0]} ${words[at + 1]?.[0]}`;
  let plain = CODE_COMMANDS[command];
  if (plain === undefined) return line;
  const takesValue = (flag: string) => COMMON_VALUE.test(flag) || (command === "app update" && UPDATE_VALUE.test(flag));
  let out = "";
  let from = 0;
  let first = plain > 0;
  let previous = "";
  for (const m of words.slice(at + 2)) {
    const w = m[0];
    const eq = w.indexOf("=");
    if (takesValue(previous) || takesValue(eq < 0 ? w : w.slice(0, eq))) {
      previous = takesValue(previous) ? "" : w;
      continue;
    }
    let masked = w;
    const isCode = CODE_SHAPE.test(w);
    if (isCode && CODE_FLAG.test(previous)) masked = "***";
    else if (w.startsWith("-")) {
      // Tek karakter kod olamaz: `-www=1` olduğu gibi kalır.
      if (eq >= 0 && w.length > eq + 2 && CODE_SHAPE.test(w.slice(eq + 1))) masked = `${w.slice(0, eq)}=***`;
    } else if (command === "app auto-deploy" && plain === 2) {
      if (isCode) masked = "***";
      plain--;
    } else if (plain > 0) {
      if (first && isCode && !APP_NAME.test(w)) masked = "***";
      first = false;
      plain--;
    } else if (isCode) masked = "***";
    previous = w;
    out += line.slice(from, m.index) + masked;
    from = m.index! + w.length;
  }
  return out + line.slice(from);
}

/** Go'daki maskedFlags. Değer tırnaklı olabilir, kapanmamış tırnak satırın sonuna kadar gider. */
const MASKED_VALUE = /(^|\s)(--?(?:env|build-arg))(=|\s+)((?:"(?:\\.|[^"\\])*(?:"|$)|'[^']*(?:'|$)|[^\s"'])+)/g;

function maskEnvValues(line: string): string {
  return line.replace(MASKED_VALUE, (_, before: string, flag: string, gap: string, value: string) => {
    const eq = value.indexOf("=");
    return `${before}${flag}${gap}${eq < 0 ? "" : `${value.slice(0, eq).replace(/["']/g, "")}=`}***`;
  });
}

/**
 * Yankı için: -env ve -build-arg değerleri, ayrıca login, session ve totp alt komutundan sonraki tireli olmayan sözcükler
 * (kod, kurtarma kodu) *** olur; Go'daki Redact ile aynı kural. Tırnaklı
 * boşluklu değer parçalanır ve fazladan maskelenir (güvenli yön). Yalnız
 * görünüm; çalışan satır değişmez.
 */
export function maskSecretWords(typed: string): string {
  const line = maskEnvValues(typed);
  const words = [...line.matchAll(/\S+/g)];
  let at = words[0]?.[0] === "kadran" ? 1 : 0;
  const head = words[at]?.[0];
  if (head !== "login" && head !== "session" && head !== "totp") return maskTypedCodes(line, words, at);
  at += head === "login" ? 1 : 2;
  if (head === "session" && SIGN_IN_POLICIES.includes(words[at]?.[0] as SignInPolicy)) at++;
  let out = line;
  for (const m of words.slice(at).reverse()) {
    const w = m[0];
    const eq = w.indexOf("=");
    let masked = w;
    if (!w.startsWith("-")) masked = "***";
    else if (eq >= 0) masked = `${w.slice(0, eq)}=***`;
    out = out.slice(0, m.index) + masked + out.slice(m.index! + w.length);
  }
  return out;
}

/**
 * `at` alan işlevler saati dışarıdan alır (epoch ms); süre bloğun başlığında durur.
 * Satır gönderilirken: yazılan satır yankılanır, çalışma başlıyor sayılır.
 * Kart açıkken (R17) hiçbir şey değişmez; çağıran canRun ile köprüye de gitmez.
 */
export function begin(s: ConsoleSession, server: string, line: string, at: number): ConsoleSession {
  if (s.card !== null) return s;
  const name = server === "" ? "–" : server;
  const buffer = appendCommand(s.buffer, name, maskSecretWords(line), at);
  return {
    ...s,
    buffer,
    echoLine: buffer.lines[buffer.lines.length - 1]?.id ?? null,
    starting: true,
    run: null,
    runServer: server,
    root: isRootLine(line),
    input: false,
  };
}

const isFinished = (s: ConsoleSession, id: string): boolean => s.finished.some((f) => f.run === id);

/** consoleRun kimliği döndü. Olaylar önce geldiyse zaten benimsenmiştir. */
export function started(s: ConsoleSession, runId: string): ConsoleSession {
  if (s.run === runId) return { ...s, starting: false };
  if (isFinished(s, runId)) return { ...s, starting: false };
  return { ...s, starting: false, run: runId };
}

/** consoleRun reddedildi (köprü hatası): kilit açılır, sebep stderr olarak görünür. */
export function startFailed(s: ConsoleSession, message: string, at: number): ConsoleSession {
  const buffer = append(s.buffer, "err", `${message}\n`);
  return {
    ...s,
    buffer: s.echoLine === null ? buffer : finish(buffer, s.echoLine, 1, at),
    echoLine: null,
    starting: false,
    run: null,
    input: false,
  };
}

/** Bu kimlik geçerli çalışma mı; başlarken bilinmeyen yeni kimlik benimsenir. */
function claim(s: ConsoleSession, id: string): ConsoleSession | null {
  if (s.run === id) return s;
  if (s.run === null && s.starting && !isFinished(s, id)) return { ...s, run: id };
  return null;
}

function finishRun(s: ConsoleSession, id: string, exit: number, at: number): ConsoleSession {
  // R14: sıfırla biten komutta kart açık kalır (totp enable kurtarma kodlarını
  // en son basar); sıfır dışında hemen kapanır. R17: yalnız kartı üreten
  // çalışmanın bitişi; başka çalışmanın hatası kartı silmez.
  const closes = exit !== 0 && s.cardRun === id;
  return {
    ...s,
    buffer: s.echoLine === null ? endLine(s.buffer) : finish(s.buffer, s.echoLine, exit, at),
    echoLine: null,
    run: null,
    input: false,
    finished: [...s.finished, { run: id, line: s.echoLine }].slice(-FINISHED_KEPT),
    card: closes ? null : s.card,
    cardRun: closes ? null : s.cardRun,
  };
}

/** Go'dan gelen konsol olayı. `console:use` arayüzün işidir (kenar çubuğu), burada yok sayılır. */
export function applyEvent(s: ConsoleSession, event: ConsoleEvent, secretNote: string, at: number): ConsoleSession {
  switch (event.name) {
    case "console:clear":
      return clearOutput(s);
    case "console:output": {
      const { run, stream, data } = event.data;
      const owner = claim(s, run);
      if (owner) return { ...owner, buffer: append(owner.buffer, stream, data) };
      const late = s.finished.find((f) => f.run === run);
      return { ...s, buffer: appendTo(s.buffer, late?.line ?? null, stream, data) };
    }
    case "console:input": {
      const owner = claim(s, event.data.run);
      return owner ? { ...owner, input: true } : s;
    }
    case "console:secret": {
      const owner = claim(s, event.data.run);
      if (!owner || event.data.data === "") return s;
      // Tamponda yalnız bir not satırı; kartın metni asla.
      const last = owner.buffer.lines[owner.buffer.lines.length - 1];
      const noted = owner.card !== null || (last?.stream === "note" && last.text === secretNote);
      const buffer = noted ? owner.buffer : append(owner.buffer, "note", `${secretNote}\n`);
      // Panel kapalıyken sır hiçbir yerde tutulmaz: kart null kalır, parça düşer.
      if (!owner.panelOpen) return { ...owner, buffer };
      return { ...owner, buffer, card: (owner.card ?? "") + event.data.data, cardRun: event.data.run };
    }
    case "console:done": {
      const owner = claim(s, event.data.run);
      return owner ? finishRun(owner, event.data.run, event.data.exit, at) : s;
    }
    default:
      return s;
  }
}

/** Kullanıcı çalışan komutu durdurdu (Ctrl+C ya da düğme). Kilit bitiş olayıyla açılır. */
export function stopping(s: ConsoleSession): ConsoleSession {
  return s.echoLine === null ? s : { ...s, buffer: markStopped(s.buffer, s.echoLine) };
}

/** Kullanıcı istemi yanıtladı: istem satırı yerinde biter, yazılan metin hiçbir yere girmez. */
export function answer(s: ConsoleSession): ConsoleSession {
  return { ...s, input: false, buffer: endLine(s.buffer) };
}

/** Yanıt komuta ulaşmadı (Go reddetti): komut hâlâ bekliyor, istem yeniden açılır. */
export function inputRejected(s: ConsoleSession, runId: string, message: string): ConsoleSession {
  return s.run === runId ? { ...s, input: true, buffer: append(s.buffer, "err", `${message}\n`) } : s;
}

/** "Kaydettim": kart kapanır, içerik ve sahibi durumdan gider. */
export function closeCard(s: ConsoleSession): ConsoleSession {
  return s.card === null && s.cardRun === null ? s : { ...s, card: null, cardRun: null };
}

/** Panel açıldı ya da kapandı. Kapanınca kart silinir; komut ve kimliği durmaz. */
export function setPanelOpen(s: ConsoleSession, open: boolean): ConsoleSession {
  if (open) return s.panelOpen ? s : { ...s, panelOpen: true };
  return { ...closeCard(s), panelOpen: false };
}

export function closePanel(s: ConsoleSession): ConsoleSession {
  return setPanelOpen(s, false);
}

/** Çıktıyı temizler (Ctrl+L, `clear`); çalışma durumuna dokunmaz. */
export function clearOutput(s: ConsoleSession): ConsoleSession {
  // Kimlikler tekrar kullanılmaz (React anahtarı); çalışan komutun yankı satırı gitti, işaret kimseye yazılmaz.
  const finished = s.finished.map((f) => ({ ...f, line: null }));
  return { ...s, buffer: { ...emptyBuffer(), next: s.buffer.next }, echoLine: null, finished };
}
