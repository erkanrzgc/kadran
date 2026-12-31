/**
 * Konsol oturumu: çalışma kimliği, istem kilidi, sunucu kilidi ve gizli çıktı
 * kartı. Saf işlevler; arayüz yalnız bunları çağırır.
 */

import { test } from "node:test";
import assert from "node:assert/strict";

import type { ConsoleEvent } from "../src/renderer/bridge.ts";
import {
  answer,
  answerFailed,
  applyEvent,
  begin,
  canRun,
  clearOutput,
  closeCard,
  closePanel,
  initialSession,
  isBusy,
  isRootLine,
  promptServer,
  setPanelOpen,
  started,
  startFailed,
  validAnswer,
  type ConsoleSession,
} from "../src/renderer/lib/consoleSession.ts";
import { toBlocks } from "../src/renderer/lib/consoleBlocks.ts";

const NOTE = "secret output shown in a separate card";
const RUN = "0123456789abcdef";
const OTHER = "fedcba9876543210";
const T0 = 1_000_000;

const out = (run: string, data: string, stream: "out" | "err" = "out"): ConsoleEvent => ({ name: "console:output", data: { run, stream, data } });
const secret = (run: string, data: string, keep = false): ConsoleEvent => ({ name: "console:secret", data: { run, data, keep } });
const done = (run: string, exit: number): ConsoleEvent => ({ name: "console:done", data: { run, exit } });
const input = (run: string, prompt: string, secret = false): ConsoleEvent => ({ name: "console:input", data: { run, prompt, secret } });
const apply = (s: ConsoleSession, e: ConsoleEvent): ConsoleSession => applyEvent(s, e, NOTE, T0);
const allText = (s: ConsoleSession): string => s.buffer.lines.map((l) => l.text).join("\n");

const running = (server = "hetzner", line = "status"): ConsoleSession => started(begin(setPanelOpen(initialSession(), true), server, line, T0), RUN);

test("a hidden prompt hides the answer, the next plain prompt does not", () => {
  const hidden = apply(running("hetzner", "notify gmail"), input(RUN, "app password (hidden): ", true));
  assert.deepEqual([hidden.input, hidden.inputSecret], [true, true]);
  const plain = apply(hidden, input(RUN, "Gmail address: "));
  assert.deepEqual([plain.input, plain.inputSecret], [true, false]);
});

test("panel close keeps run, closes card", () => {
  let s = apply(running(), secret(RUN, "KOD-1234"));
  assert.equal(s.card, "KOD-1234");
  s = closePanel(s);
  assert.equal(s.card, null);
  assert.equal(s.run, RUN);
  assert.equal(isBusy(s), true);
  // Panel yeniden açılınca sonraki parça kart açar; kapatma komutu durdurmadı.
  assert.equal(apply(setPanelOpen(s, true), secret(RUN, "kurtarma")).card, "kurtarma");
});

test("secret arriving while the panel is closed never enters state", () => {
  let s = setPanelOpen(running("hetzner", "totp enable"), false);
  s = apply(s, secret(RUN, "KURTARMA-KODU-1\n"));
  s = apply(s, secret(RUN, "KURTARMA-KODU-2\n"));
  assert.equal(s.card, null);
  assert.equal(s.buffer.lines.filter((l) => l.text === NOTE).length, 1);
  assert.equal(JSON.stringify(s).includes("KURTARMA"), false);
  assert.equal(s.run, RUN);
  // Yeniden açınca kısmi kart çıkmaz.
  assert.equal(setPanelOpen(s, true).card, null);
  // Oturum kapalı başlar: açılış senkronundan önce gelen sır da düşer.
  assert.equal(apply(started(begin(initialSession(), "h", "totp enable", T0), RUN), secret(RUN, "X1")).card, null);
});

// Kurulum dakikalar sürer: üretilen parola bir daha okunamaz, yalnız kullanıcı kapatınca silinir.
test("a value that cannot be shown again survives a closed panel and a failed run", () => {
  const installing = apply(running("hetzner", "app install"), secret(RUN, "PW-1\n", true));
  for (const exit of [0, 1]) {
    let s = apply(closePanel(installing), done(RUN, exit));
    assert.equal(s.card, "PW-1\n", `exit ${exit}`);
    s = setPanelOpen(s, true);
    assert.deepEqual([s.card, s.cardRun, canRun(s)], ["PW-1\n", RUN, false]);
    s = closeCard(s);
    assert.deepEqual([s.card, s.kept, s.cardRun, canRun(s)], [null, null, null, true]);
    assert.equal(JSON.stringify(s).includes("PW-1"), false);
  }
  // Panel kapalıyken gelen de tutulur; tamponda yine yalnız not vardır.
  const hidden = apply(setPanelOpen(running(), false), secret(RUN, "PW-2\n", true));
  assert.equal(hidden.card, "PW-2\n");
  assert.equal(allText(hidden).includes("PW-2"), false);
});

test("closing the panel drops the QR and keeps the recovery codes", () => {
  let s = apply(running("hetzner", "totp enable"), secret(RUN, "QR\n"));
  s = apply(s, secret(RUN, "recovery-1\n", true));
  assert.equal(s.card, "QR\nrecovery-1\n");
  s = closePanel(s);
  assert.equal(s.card, "recovery-1\n");
  assert.equal(JSON.stringify(s).includes("QR"), false);
});

test("server change keeps running prompt", () => {
  let s = begin(initialSession(), "hetzner", "deploy web", T0);
  // Başlarken (consoleRun daha dönmedi) de kilitli.
  assert.equal(promptServer(s, "gcp"), "hetzner");
  s = started(s, RUN);
  assert.equal(promptServer(s, "gcp"), "hetzner");
  assert.equal(promptServer(s, "hetzner"), "hetzner");
  s = apply(s, done(RUN, 0));
  assert.equal(promptServer(s, "gcp"), "gcp");
  assert.equal(promptServer(initialSession(), "gcp"), "gcp");
});

test("secret never enters buffer", () => {
  let s = apply(running("hetzner", "totp enable"), out(RUN, "once\n"));
  s = apply(s, secret(RUN, "otpauth://totp/x?secret=ABCDEF\n"));
  s = apply(s, secret(RUN, "QR-SATIRI\n"));
  s = apply(s, secret(RUN, "recovery-1 recovery-2\n"));
  assert.equal(s.card, "otpauth://totp/x?secret=ABCDEF\nQR-SATIRI\nrecovery-1 recovery-2\n");
  const text = allText(s);
  for (const leak of ["otpauth", "ABCDEF", "QR-SATIRI", "recovery"]) assert.equal(text.includes(leak), false, leak);
  // Tamponda yalnız tek bir not satırı var, kart parçası sayısı kadar değil.
  assert.equal(s.buffer.lines.filter((l) => l.text === NOTE).length, 1);
  assert.equal(s.buffer.lines.filter((l) => l.stream === "note").length, 1);
  // Boş parça kart açmaz.
  assert.equal(apply(running(), secret(RUN, "")).card, null);
  // Kapanınca durum null: boş dize değil.
  const closed = closeCard(s);
  assert.equal(closed.card, null);
  assert.notEqual(closed.card, "");
  assert.equal(allText(closed).includes("ABCDEF"), false);
});

test("card stays after exit 0 and closes after a non-zero exit (R14)", () => {
  const withCard = apply(running("hetzner", "totp enable"), secret(RUN, "recovery-1\n"));
  const ok = apply(withCard, done(RUN, 0));
  assert.equal(ok.card, "recovery-1\n");
  assert.equal(isBusy(ok), false);
  // "Kaydettim" ya da panelin kapanması kartı kapatır; içerik durumdan gider.
  assert.equal(closeCard(ok).card, null);
  assert.equal(closePanel(ok).card, null);

  const failed = apply(withCard, done(RUN, 1));
  assert.equal(failed.card, null);
  assert.equal(isBusy(failed), false);
  assert.equal(JSON.stringify(failed).includes("recovery-1"), false);
});

// R17: kart onu üreten çalışmaya aittir. Kart açıkken yeni satır çalışmaz;
// başka bir çalışmanın sıfır dışı bitişi kartı (tek gösterilen kurtarma
// kodlarını) silmez.
const cardOpenAfterExit0 = (): ConsoleSession =>
  apply(apply(running("hetzner", "totp enable"), secret(RUN, "recovery-1\n")), done(RUN, 0));

test("a card from run A survives run B ending non-zero (R17)", () => {
  const a = cardOpenAfterExit0();
  assert.equal(a.card, "recovery-1\n");
  // B, begin'den geçemez (kart açık); B'nin çalıştığı durum elle kurulur
  // (geç dönen consoleRun ya da eski bir çalışmanın olayları).
  for (const exit of [1, 2]) {
    let s: ConsoleSession = { ...a, starting: false, run: OTHER };
    s = apply(s, out(OTHER, "typo\n", "err"));
    assert.equal(s.run, OTHER);
    s = apply(s, done(OTHER, exit));
    assert.equal(s.card, "recovery-1\n", `exit ${exit}`);
    assert.equal(isBusy(s), false);
    // started() yolu da aynı: kimlik dönünce benimsenen çalışma.
    const viaStarted = apply(started({ ...a, starting: true }, OTHER), done(OTHER, exit));
    assert.equal(viaStarted.card, "recovery-1\n", `started, exit ${exit}`);
  }
});

test("a new line is refused while the card is open (R17)", () => {
  const a = cardOpenAfterExit0();
  assert.equal(canRun(a), false);
  // begin kartı korur: yankı yok, başlamıyor, kart aynı.
  const b = begin(a, "hetzner", "totp enable", T0);
  assert.equal(b, a);
  assert.equal(isBusy(b), false);
  assert.equal(b.card, "recovery-1\n");
  assert.equal(allText(b).includes("totp enable"), allText(a).includes("totp enable"));
  // Çalışırken (kod istemi) kart açık olsa da satır zaten kilitli: canRun yine false.
  const midRun = apply(running("hetzner", "totp enable"), secret(RUN, "SECRET\n"));
  assert.equal(canRun(midRun), false);
  assert.equal(canRun(initialSession()), true);
});

test("after I saved it a new line runs (R17)", () => {
  const saved = closeCard(cardOpenAfterExit0());
  assert.equal(saved.card, null);
  assert.equal(canRun(saved), true);
  const next = started(begin(saved, "hetzner", "status", T0), OTHER);
  assert.equal(next.run, OTHER);
  assert.ok(allText(next).includes("hetzner › status"));
  // Kapanan kartın kimliği de gitti: yeni çalışmanın sırrı yeni kart açar.
  const fresh = apply(next, secret(OTHER, "new-secret\n"));
  assert.equal(fresh.card, "new-secret\n");
  assert.equal(apply(fresh, done(OTHER, 1)).card, null);
  // Panelin kapanması da kartı kapatır ve satırın önünü açar.
  const closed = closePanel(cardOpenAfterExit0());
  assert.equal(closed.card, null);
  assert.equal(canRun(closed), true);
});

test("the card still closes when its own run ends non-zero (R17)", () => {
  const withCard = apply(running("hetzner", "totp enable"), secret(RUN, "recovery-1\n"));
  for (const exit of [1, 2, 130]) {
    const failed = apply(withCard, done(RUN, exit));
    assert.equal(failed.card, null, `exit ${exit}`);
    assert.equal(canRun(failed), true);
    assert.equal(JSON.stringify(failed).includes("recovery-1"), false);
  }
});

test("events before consoleRun resolves are not dropped", () => {
  let s = begin(initialSession(), "hetzner", "status", T0);
  s = apply(s, out(RUN, "ilk\n"));
  s = apply(s, input(RUN, "kod: "));
  assert.equal(s.run, RUN);
  assert.equal(s.input, true);
  s = started(s, RUN);
  assert.equal(s.run, RUN);
  assert.equal(isBusy(s), true);
  assert.ok(allText(s).includes("ilk"));
});

test("a run that finishes before consoleRun resolves does not relock the prompt", () => {
  let s = begin(initialSession(), "hetzner", "status", T0);
  s = apply(s, out(RUN, "tamam\n"));
  s = apply(s, done(RUN, 0));
  assert.equal(isBusy(s), true, "consoleRun henüz dönmedi");
  s = started(s, RUN);
  assert.equal(isBusy(s), false);
  assert.equal(s.run, null);
  // Done sonrası gelen output eklenir, istemi yeniden kilitlemez.
  s = apply(s, out(RUN, "geç\n"));
  assert.equal(isBusy(s), false);
  assert.ok(allText(s).includes("geç"));
});

test("output after done is appended without reopening or relocking", () => {
  let s = apply(running(), out(RUN, "bir\n"));
  s = apply(s, done(RUN, 0));
  s = apply(s, out(RUN, "sonradan\n"));
  assert.equal(isBusy(s), false);
  assert.equal(s.run, null);
  assert.ok(allText(s).includes("sonradan"));
  // Eski çalışmanın done'u yeni çalışmayı açmaz.
  const next = started(begin(s, "hetzner", "status", T0), OTHER);
  assert.equal(apply(next, done(RUN, 0)).run, OTHER);
  assert.equal(apply(next, out(RUN, "eski\n")).run, OTHER);
});

test("answering a prompt never puts the typed text anywhere", () => {
  let s = apply(running("hetzner", "login"), out(RUN, "TOTP code: "));
  s = apply(s, input(RUN, "TOTP code: "));
  assert.equal(s.input, true);
  assert.equal(s.buffer.lines.at(-1)!.open, true);
  // answer() metin almaz; istem satırı yerinde bitirilir.
  assert.equal(answer.length, 1);
  s = answer(s);
  assert.equal(s.input, false);
  assert.equal(s.buffer.lines.at(-1)!.open, false);
  assert.equal(s.buffer.lines.at(-1)!.text, "TOTP code: ");
  assert.equal(s.buffer.lines.length, 2);
});

test("a stray input event for another run is ignored", () => {
  const s = apply(running(), input(OTHER, "x: "));
  assert.equal(s.input, false);
});

test("begin echoes the line; done marks the echo line, not the output", () => {
  let s = begin(initialSession(), "hetzner", "status", T0);
  assert.equal(s.buffer.lines[0]!.text, "hetzner › status");
  assert.equal(s.buffer.lines[0]!.stream, "echo");
  s = apply(started(s, RUN), out(RUN, "ok\n"));
  s = apply(s, done(RUN, 1));
  assert.equal(s.buffer.lines[0]!.exit, 1);
  assert.equal(s.buffer.lines.at(-1)!.exit, null);
});

test("startFailed unlocks and shows the error", () => {
  const s = startFailed(begin(initialSession(), "hetzner", "status", T0), "busy", T0);
  assert.equal(isBusy(s), false);
  assert.equal(s.buffer.lines.at(-1)!.text, "busy");
  assert.equal(s.buffer.lines.at(-1)!.stream, "err");
});

test("clear event and Ctrl+L empty the buffer; the run state stays", () => {
  const s = apply(running(), out(RUN, "x\n"));
  assert.deepEqual(clearOutput(s).buffer.lines, []);
  const cleared = apply(s, { name: "console:clear", data: {} });
  assert.deepEqual(cleared.buffer.lines, []);
  assert.equal(cleared.run, RUN);
});

test("the prompt shows # only while a root-class line runs", () => {
  assert.equal(isRootLine("key list"), true);
  assert.equal(isRootLine("kadran key add ./k.pub"), true);
  assert.equal(isRootLine("totp reset"), true);
  assert.equal(isRootLine("vault save -again"), true);
  assert.equal(isRootLine("backup restore kadran-20261230T120000Z.db"), true);
  assert.equal(isRootLine("leftovers remove blog"), true);
  assert.equal(isRootLine("kadran uninstall -keep-data"), true);
  assert.equal(isRootLine("gitlab connect"), true);
  assert.equal(isRootLine("gitlab status"), false);
  assert.equal(isRootLine("backup list"), false);
  assert.equal(isRootLine("totp status"), false);
  assert.equal(isRootLine("status"), false);
  assert.equal(begin(initialSession(), "hetzner", "key list", T0).root, true);
  assert.equal(begin(initialSession(), "hetzner", "status", T0).root, false);
});

test("clear during run never marks output", () => {
  let s = begin(initialSession(), "hetzner", "logs -f web", T0);
  s = apply(started(s, RUN), out(RUN, "a\nb\n"));
  s = clearOutput(s);
  s = apply(s, out(RUN, "c\nd\n"));
  s = apply(s, done(RUN, 130));
  assert.deepEqual(s.buffer.lines.map((l) => l.exit), [null, null]);
});

test("line ids stay unique across a clear", () => {
  let s = begin(initialSession(), "hetzner", "status", T0);
  s = apply(started(s, RUN), out(RUN, "a\nb\n"));
  const before = s.buffer.lines.map((l) => l.id);
  s = apply(clearOutput(s), out(RUN, "c\nd\n"));
  const all = [...before, ...s.buffer.lines.map((l) => l.id)];
  assert.equal(new Set(all).size, all.length);
});

test("begin masks positional secrets after login and totp in the echo line", () => {
  const cases: Array<[string, string]> = [
    ["login 123456", "hetzner › login ***\n"],
    ["login -recovery ABCD-EFGH", "hetzner › login -recovery ***\n"],
    ["totp disable 123456", "hetzner › totp disable ***\n"],
    ["kadran totp enable 123456", "hetzner › kadran totp enable ***\n"],
    ["session policy 7d", "hetzner › session policy 7d\n"],
    ["session policy 7d 123456", "hetzner › session policy 7d ***\n"],
    ["session policy AAAAA-BBBBB", "hetzner › session policy ***\n"],
    ["backup create 123456", "hetzner › backup create ***\n"],
    ["backup create 123 456", "hetzner › backup create *** ***\n"],
    ["kadran github disconnect ABCDE-FGHIJ", "hetzner › kadran github disconnect ***\n"],
    ["app delete hello-world", "hetzner › app delete hello-world\n"],
    ["app auto-deploy on hello-world 123456", "hetzner › app auto-deploy on hello-world ***\n"],
    ["kadran app auto-deploy off web abcde-fghij", "hetzner › kadran app auto-deploy off web ***\n"],
    ["app auto-deploy on 123456", "hetzner › app auto-deploy on ***\n"],
    ["app auto-deploy abcde-fghij 123456", "hetzner › app auto-deploy *** ***\n"],
    ["app update -branch=login-fixes web", "hetzner › app update -branch=login-fixes web\n"],
    ["app update -branch login-fixes web 123456", "hetzner › app update -branch login-fixes web ***\n"],
    ["app update --replicas 2 web a@host ABCDE-FGHIJ", "hetzner › app update --replicas 2 web a@host ***\n"],
    ["app update -www 123456 web", "hetzner › app update -www *** web\n"],
    ["app update -branch main -code 123456 web", "hetzner › app update -branch main -code *** web\n"],
    ["app update -branch=main web ABCDEFGHIJ", "hetzner › app update -branch=main web ***\n"],
    ["backup create abcdefghij", "hetzner › backup create ***\n"],
    ["backup create -s production", "hetzner › backup create -s production\n"],
    ["backup create -s=production ABCDEFGHIJ", "hetzner › backup create -s=production ***\n"],
    ["db upgrade -timeout 30m storefront 123456", "hetzner › db upgrade -timeout 30m storefront ***\n"],
    ["app update -www=1 web", "hetzner › app update -www=1 web\n"],
    ["app update -www=123456 web", "hetzner › app update -www=*** web\n"],
    ["app delete -branch 123456 web", "hetzner › app delete -branch *** web\n"],
    ["app delete -recovery abcde-fghij web", "hetzner › app delete -recovery *** web\n"],
    ["app delete -live web 123456", "hetzner › app delete -live web ***\n"],
    ["app delete ABCDE-FGHIJ web", "hetzner › app delete *** web\n"],
    ["db delete -skip-backup hello-world", "hetzner › db delete -skip-backup hello-world\n"],
    ["app delete web -code=123456 a@host", "hetzner › app delete web -code=*** a@host\n"],
    ["redis restore web 20261227 123456", "hetzner › redis restore web 20261227 ***\n"],
    ["app list", "hetzner › app list\n"],
    ["deploy web", "hetzner › deploy web\n"],
    ["login", "hetzner › login\n"],
  ];
  for (const [line, want] of cases) {
    assert.equal(begin(initialSession(), "hetzner", line, T0).buffer.lines[0]!.text, want.trimEnd(), line);
  }
});

test("startFailed ends the echo line as failed and clears the echo id", () => {
  const s = startFailed(begin(initialSession(), "hetzner", "status", T0), "bridge down", T0);
  assert.equal(s.echoLine, null);
  assert.equal(s.buffer.lines[0]!.stream, "echo");
  assert.notEqual(s.buffer.lines[0]!.exit, undefined);
  assert.notEqual(s.buffer.lines[0]!.exit, 0);
});

test("blok başlığı arıtılmış komutu taşır", () => {
  const shown = begin(initialSession(), "hetzner", 'app update "-env" TOKEN=sir web', T0).buffer.lines.at(-1)!;
  assert.equal(shown.head!.command, "app update -env TOKEN=*** web");
  assert.equal(shown.text.includes("sir"), false);
});

test("reddedilen yanıt komutu bırakmaz: çalışma sürer, istem olduğu gibi kalır", () => {
  const waiting = apply(running("hetzner", "login"), input(RUN, "TOTP code: "));
  // Gönderilmeden reddedildi: istem açık kalır, yeniden yazılan kod yeni komut olmaz.
  let s = answerFailed(waiting, RUN, "neden");
  assert.deepEqual([s.run, s.input, isBusy(s)], [RUN, true, true]);
  assert.equal(s.buffer.lines.at(-1)!.stream, "err");
  // Go artık yanıt beklemiyordu: istem kapalı kalır, bitişi Go bildirir.
  s = answerFailed(answer(waiting), RUN, "neden");
  assert.deepEqual([s.run, s.input, isBusy(s)], [RUN, false, true]);
  const over = apply(s, done(RUN, 1));
  assert.equal(answerFailed(over, RUN, "geç"), over);
});

test("yanıt Go'nun kuralıyla gönderilmeden denetlenir", () => {
  for (const ok of ["", "123456", "x".repeat(256), "ş".repeat(128), "iki söz"]) assert.equal(validAnswer(ok), true, JSON.stringify(ok));
  for (const bad of ["x".repeat(257), "ş".repeat(129), "12" + String.fromCharCode(0x200b) + "3456", "a\tb"]) assert.equal(validAnswer(bad), false, JSON.stringify(bad));
});

test("gecikmiş çıktı yeni komutun bloğuna değil kendi bloğuna girer", () => {
  let s = apply(running("hetzner", "status"), out(RUN, "bir\n"));
  s = apply(s, done(RUN, 0));
  s = started(begin(s, "hetzner", "app list", T0), OTHER);
  s = apply(s, out(OTHER, "yeni\n"));
  s = apply(s, out(RUN, "geç\n"));
  s = apply(s, out(OTHER, "yeni 2\n"));
  const blocks = toBlocks(s.buffer.lines);
  assert.deepEqual(blocks.map((b) => b.lines.map((l) => l.text)), [["bir", "geç"], ["yeni", "yeni 2"]]);
  assert.equal(new Set(s.buffer.lines.map((l) => l.id)).size, s.buffer.lines.length);
  // Ekran temizlendiyse eski komutun kuyruğu geri gelmez.
  s = started(begin(clearOutput(s), "hetzner", "status", T0), "00000000000000aa");
  assert.deepEqual(apply(s, out(RUN, "çok geç\n")).buffer.lines, s.buffer.lines);
});

test("sekiz komut önceki çıktı da yeni çalışma sanılmaz", () => {
  let s = initialSession();
  const id = (n: number) => n.toString(16).padStart(16, "0");
  for (let n = 1; n <= 10; n++) s = apply(apply(started(begin(s, "hetzner", `cmd${n}`, T0), id(n)), out(id(n), `o${n}\n`)), done(id(n), 0));
  s = apply(begin(s, "hetzner", "status", T0), out(id(1), "geç\n"));
  assert.equal(s.run, null, "eski kimlik yeni çalışma sayılmadı");
  assert.deepEqual(toBlocks(s.buffer.lines)[0]!.lines.map((l) => l.text), ["o1", "geç"]);
});
