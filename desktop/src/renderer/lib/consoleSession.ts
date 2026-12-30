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
 *
 * Bir daha okunamayan değerler (`keep`: üretilen parola, kurtarma kodları)
 * `kept`te de durur ve yalnız closeCard ile silinir: dakikalar süren kurulumda
 * panel kapansa ya da komut hata verse parola kaybolmaz, panel açılınca görünür.
 */

import type { ConsoleEvent } from "../bridge.ts";
import { append, appendCommand, appendTo, emptyBuffer, endLine, finish, markStopped, type BufferState } from "./consoleBuffer.ts";
import { CONTROL, maskSecretWords, splitWords } from "./consoleRedact.ts";

const FINISHED_KEPT = 64;
const ANSWER_MAX_BYTES = 256;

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
  /** İstem gizli bir değer istiyor: yanıt yazılırken nokta görünür. */
  readonly inputSecret: boolean;
  /** Gizli çıktı kartı; kapalıyken null (boş dize değil). */
  readonly card: string | null;
  /** Kartın bir daha okunamayacak kısmı; yoksa null. */
  readonly kept: string | null;
  /** Kartı üreten çalışmanın kimliği; kart kapalıyken null. */
  readonly cardRun: string | null;
  /** Panel acik mi. Kapaliyken gizli cikti karta girmez (yalniz not satiri). */
  readonly panelOpen: boolean;
}

export function initialSession(): ConsoleSession {
  return { buffer: emptyBuffer(), starting: false, run: null, runServer: null, echoLine: null, root: false, finished: [], input: false, inputSecret: false, card: null, kept: null, cardRun: null, panelOpen: false };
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
  const words = splitWords(line);
  if (words[0] === "kadran") words.shift();
  if (words[0] === "uninstall") return true;
  if (words[0] === "leftovers") return ["list", "remove"].includes(words[1] ?? "");
  if (words[0] === "gitlab") return ["connect", "disconnect"].includes(words[1] ?? "");
  if (words[0] === "key") return ["list", "add", "remove"].includes(words[1] ?? "");
  return (words[0] === "totp" && words[1] === "reset") || (words[0] === "vault" && words[1] === "save") || (words[0] === "backup" && words[1] === "restore");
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
  // en son basar); sıfır dışında tek seferlik değerler dışındaki kısmı hemen gider. R17: yalnız kartı üreten
  // çalışmanın bitişi; başka çalışmanın hatası kartı silmez.
  const closes = exit !== 0 && s.cardRun === id;
  return {
    ...s,
    buffer: s.echoLine === null ? endLine(s.buffer) : finish(s.buffer, s.echoLine, exit, at),
    echoLine: null,
    run: null,
    input: false,
    finished: [...s.finished, { run: id, line: s.echoLine }].slice(-FINISHED_KEPT),
    ...(closes ? onlyKept(s) : {}),
  };
}

/** Karttan yeniden okunabilen kısım (TOTP kurulumunun QR'ı) gider, tek seferlik değerler kalır. */
function onlyKept(s: ConsoleSession): Pick<ConsoleSession, "card" | "cardRun"> {
  return { card: s.kept, cardRun: s.kept === null ? null : s.cardRun };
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
      return owner ? { ...owner, input: true, inputSecret: event.data.secret } : s;
    }
    case "console:secret": {
      const owner = claim(s, event.data.run);
      if (!owner || event.data.data === "") return s;
      // Tamponda yalnız bir not satırı; kartın metni asla.
      const last = owner.buffer.lines[owner.buffer.lines.length - 1];
      const noted = owner.card !== null || (last?.stream === "note" && last.text === secretNote);
      const buffer = noted ? owner.buffer : append(owner.buffer, "note", `${secretNote}\n`);
      const { run, data, keep } = event.data;
      // Panel kapalıyken yeniden okunabilen sır hiçbir yerde tutulmaz: parça düşer.
      if (!owner.panelOpen && !keep) return { ...owner, buffer };
      return { ...owner, buffer, card: (owner.card ?? "") + data, kept: keep ? (owner.kept ?? "") + data : owner.kept, cardRun: run };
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

/** Go'nun kabul edeceği yanıt mı: en çok 256 bayt, denetim ya da görünmez karakter yok (guard.ConsoleInput). */
export function validAnswer(text: string): boolean {
  return !CONTROL.test(text) && new TextEncoder().encode(text).length <= ANSWER_MAX_BYTES;
}

/**
 * Yanıt komuta ulaşmadı. Komut sürüyor sayılır: unutulursa yeniden yazılan kod
 * yeni komut olur ve geçmişe düşer. İstem değişmez: gönderilmeden reddedilen
 * yanıtta açık kalır, Go'nun reddettiğinde (komut artık beklemiyor) kapalıdır.
 */
export function answerFailed(s: ConsoleSession, runId: string, message: string): ConsoleSession {
  return s.run === runId ? { ...s, buffer: append(s.buffer, "err", `${message}\n`) } : s;
}

/** "Kaydettim": kart kapanır, içerik ve sahibi durumdan gider. */
export function closeCard(s: ConsoleSession): ConsoleSession {
  return s.card === null && s.cardRun === null ? s : { ...s, card: null, kept: null, cardRun: null };
}

/** Panel açıldı ya da kapandı. Kapanınca kartın yalnız tek seferlik değerleri kalır; komut ve kimliği durmaz. */
export function setPanelOpen(s: ConsoleSession, open: boolean): ConsoleSession {
  if (open) return s.panelOpen ? s : { ...s, panelOpen: true };
  return { ...s, ...onlyKept(s), panelOpen: false };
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
