/**
 * Konsol çıktısının komut komut bloklara ayrılması: başlık, durum, süre,
 * katlama ve kopyalanan metin.
 */

import { test } from "node:test";
import assert from "node:assert/strict";

import { append, appendCommand, emptyBuffer, finish, markStopped, MAX_LINES, type BufferState } from "../src/renderer/lib/consoleBuffer.ts";
import { blockState, COPY_MAX, FOLD_OVER, isOpen, outputText, sameBlock, toBlocks, tookMs } from "../src/renderer/lib/consoleBlocks.ts";

const T0 = 1_000_000;

function command(state: BufferState, line: string, output: string[], exit: number | null, at = T0): BufferState {
  let b = appendCommand(state, "hetzner", line, at);
  const id = b.lines.at(-1)!.id;
  if (output.length > 0) b = append(b, "out", output.join("\n") + "\n");
  return exit === null ? b : finish(b, id, exit, at + 320);
}

test("her komut kendi çıktısıyla ayrı blok olur", () => {
  let b = command(emptyBuffer(), "status", ["a", "b"], 0);
  b = command(b, "app list", ["c"], 1);
  const blocks = toBlocks(b.lines);
  assert.equal(blocks.length, 2);
  assert.deepEqual(blocks.map((x) => x.head!.head!.command), ["status", "app list"]);
  assert.deepEqual(blocks.map((x) => x.lines.map((l) => l.text)), [["a", "b"], ["c"]]);
  assert.deepEqual(blocks.map((x) => x.id), [b.lines[0]!.id, b.lines[3]!.id]);
});

test("başlığı 5.000 sınırıyla düşen çıktı başlıksız blokta kalır", () => {
  const long = Array.from({ length: MAX_LINES + 5 }, (_, i) => `x${i}`);
  const b = command(emptyBuffer(), "logs web", long, 0);
  const blocks = toBlocks(b.lines);
  assert.equal(blocks.length, 1);
  assert.equal(blocks[0]!.head, null);
  assert.equal(blocks[0]!.lines.length, MAX_LINES);
  assert.equal(blockState(blocks[0]!), null);
  assert.deepEqual(toBlocks([]), []);
});

test("blok durumu: sürüyor, bitti, hata, kullanıcı durdurdu", () => {
  const state = (b: BufferState) => blockState(toBlocks(b.lines).at(-1)!);
  assert.equal(state(command(emptyBuffer(), "status", [], null)), "running");
  assert.equal(state(command(emptyBuffer(), "status", [], 0)), "ok");
  assert.equal(state(command(emptyBuffer(), "status", [], 2)), "bad");

  const running = command(emptyBuffer(), "logs -f web", ["x"], null);
  const id = running.lines[0]!.id;
  const stopped = markStopped(running, id);
  assert.equal(state(stopped), "running", "bitiş gelene kadar sürüyor");
  assert.equal(state(finish(stopped, id, 1, T0)), "stopped");
  // Durdurma yetişmeden sıfırla bitti: başarı başarıdır.
  assert.equal(state(finish(stopped, id, 0, T0)), "ok");
  assert.equal(running.lines[0]!.head!.stopped, false, "önceki durum değişmez");
});

test("süre başlangıçtan bitişe; sürerken şimdiye kadar, saat geri giderse sıfır", () => {
  const done = toBlocks(command(emptyBuffer(), "status", [], 0).lines)[0]!;
  assert.equal(tookMs(done, T0 + 99_999), 320);
  const running = toBlocks(command(emptyBuffer(), "status", [], null).lines)[0]!;
  assert.equal(tookMs(running, T0 + 1500), 1500);
  assert.equal(tookMs(running, T0 - 5), 0);
  assert.equal(tookMs({ id: 1, head: null, lines: [] }, T0), null);
});

test("son blok açık, eskiler yalnız kısaysa açık; kullanıcının seçimi kazanır", () => {
  const rows = (n: number) => Array.from({ length: n }, (_, i) => `r${i}`);
  let b = command(emptyBuffer(), "short", rows(FOLD_OVER), 0);
  b = command(b, "long", rows(FOLD_OVER + 1), 0);
  b = command(b, "last", rows(FOLD_OVER + 1), 0);
  const blocks = toBlocks(b.lines);
  const none = new Map<number, boolean>();
  assert.deepEqual(blocks.map((x, i) => isOpen(x, i === blocks.length - 1, none)), [true, false, true]);
  const chosen = new Map([[blocks[0]!.id, false], [blocks[1]!.id, true]]);
  assert.deepEqual(blocks.map((x, i) => isOpen(x, i === blocks.length - 1, chosen)), [false, true, true]);
});

test("kopya yalnız komutun çıktısı; konsolun notu ve başlık girmez", () => {
  let b = appendCommand(emptyBuffer(), "hetzner", "totp enable", T0);
  b = append(b, "out", "bir\n");
  b = append(b, "note", "secret output shown in a separate card\n");
  b = append(b, "err", "iki\n");
  assert.equal(outputText(toBlocks(b.lines)[0]!), "bir\niki");
  assert.equal(outputText({ id: 1, head: null, lines: [] }), "");
});

test("uzun çıktının sonu kopyalanır, satır ortasından başlamaz", () => {
  const long = Array.from({ length: 3000 }, (_, i) => `satir ${i} ${"x".repeat(40)}`);
  const text = outputText(toBlocks(command(emptyBuffer(), "logs web", long, 0).lines)[0]!);
  assert.ok(text.length <= COPY_MAX, `${text.length}`);
  assert.ok(text.length > COPY_MAX - 100);
  assert.match(text, /^satir \d+ x+\n/);
  assert.ok(text.endsWith(long.at(-1)!));
  // Sınırdan uzun tek satır: satır başı yok, sonu yine kopyalanır.
  const huge = Array.from({ length: 1 }, () => "y".repeat(8000));
  assert.equal(outputText(toBlocks(command(emptyBuffer(), "x", huge, 0).lines)[0]!).length, 8000);
});

test("değişmeyen blok yeniden çizilmez, değişen çizilir", () => {
  const first = command(emptyBuffer(), "status", ["a"], 0);
  const second = appendCommand(first, "hetzner", "logs", T0);
  const [a1] = toBlocks(first.lines);
  const [a2, b2] = toBlocks(second.lines);
  assert.notEqual(a1, a2);
  assert.equal(sameBlock(a1!, a2!), true);
  const more = toBlocks(append(second, "out", "x\n").lines)[1]!;
  assert.equal(sameBlock(b2!, more), false, "satır eklendi");
  // İki satırlı blok: tek satırda ilk satır da değişir, son satır denetimi sınanmaz.
  const half = append(second, "out", "ilk\nx");
  const [before, grown] = [half, append(half, "out", "y")].map((s) => toBlocks(s.lines)[1]!);
  assert.equal(before!.lines[0], grown!.lines[0]);
  assert.equal(before!.lines.length, grown!.lines.length);
  assert.equal(sameBlock(before!, grown!), false, "yarım satır büyüdü");
  const ended = toBlocks(finish(second, second.lines.at(-1)!.id, 0, T0).lines)[1]!;
  assert.equal(sameBlock(b2!, ended), false, "başlık değişti");
  // Baştan bir satır düşüp sona bir satır eklenince sayı aynı kalır.
  const full = toBlocks(command(emptyBuffer(), "logs", Array.from({ length: MAX_LINES + 1 }, (_, i) => `x${i}`), null).lines)[0]!;
  const slid = { ...full, lines: [...full.lines.slice(1), full.lines[0]!] };
  assert.equal(sameBlock(full, slid), false);
});

test("başlığı düşen blok kapanmaz: açacak düğmesi yok", () => {
  const long = Array.from({ length: MAX_LINES + 5 }, (_, i) => `x${i}`);
  const b = command(command(emptyBuffer(), "logs web", long, 0), "status", ["a"], 0);
  const [first] = toBlocks(b.lines);
  assert.equal(first!.head, null);
  assert.equal(isOpen(first!, false, new Map()), true);
});
