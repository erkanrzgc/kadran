/** Duman testinin ortak adımları: değerlendir, bekle, bas, yaz, ölç. */

import type { ConsoleBox } from "./console-journey.ts";

/** Pencereye ulaşan taraf: değerlendirme, ekran görüntüsü ve boyut. */
export interface Page {
  evaluate(code: string): Promise<unknown>;
  screenshot(name: string): Promise<void>;
  resize(width: number, height: number): Promise<void>;
  /** Konsolun şimdiye dek istediği onay kutuları (sahte Host kaydı). */
  boxes(): Promise<ConsoleBox[]>;
}

const ROOT_POLL_MS = 100;

const ROOT_TIMEOUT_MS = 15_000;

const EVALUATE_TIMEOUT_MS = 30_000;

/** Sınırlı: takılan arayüz testi sonsuza dek asmaz, neyin takıldığını söyleyerek düşer. */
export async function evaluate<T>(win: Page, code: string): Promise<T> {
  let timer: NodeJS.Timeout | undefined;
  const timeout = new Promise<never>((_, reject) => {
    timer = setTimeout(() => reject(new Error(`renderer did not answer: ${code.slice(0, 120)}`)), EVALUATE_TIMEOUT_MS);
  });
  try {
    return (await Promise.race([win.evaluate(code), timeout])) as T;
  } finally {
    clearTimeout(timer);
  }
}

/**
 * waitForRoot: React kökü bir IPC gidiş-dönüşünden SONRA çizilebilir
 * (main.tsx görünümü yükleyip öyle render edecek), bu yüzden tek bir
 * anlık yoklama yerine sınırlı süre yoklanır.
 */
export async function waitForRoot(win: Page): Promise<boolean> {
  const probe = "Boolean(document.querySelector('[data-testid=\"app\"]'))";
  const deadline = Date.now() + ROOT_TIMEOUT_MS;
  for (;;) {
    if (await evaluate<boolean>(win, probe)) return true;
    if (Date.now() >= deadline) return false;
    await new Promise((resolve) => setTimeout(resolve, ROOT_POLL_MS));
  }
}

export const id = (name: string): string => `[data-testid="${name}"]`;

export const q = (selector: string): string => `document.querySelector(${JSON.stringify(selector)})`;

export async function waitFor(win: Page, expr: string, label: string, timeoutMs = 15_000): Promise<void> {
  const until = Date.now() + timeoutMs;
  while (Date.now() < until) {
    if (await evaluate<boolean>(win, `Boolean(${expr})`)) return;
    await new Promise((r) => setTimeout(r, 100));
  }
  // Üstü tamamen örtülen pencere gizli sayılır ve yoklamalar durur; o düşüş ürünün hatası değildir.
  const hidden = await evaluate<boolean>(win, "document.hidden");
  throw new Error(`timed out waiting for ${label}${hidden ? " (the window is covered or minimized, so the page is paused)" : ""}`);
}

/**
 * Kullanıcı gibi tıklar: öğe görünür olmalı ve tıklama noktasında üstte o olmalı.
 * el.click() tek başına display:none düğmeye de, bildirimin altındakine de basardı.
 * Kapalı düğmeye basılmaz: açılması beklenir, açılmazsa test düşer.
 */
export async function click(win: Page, selector: string): Promise<void> {
  await waitFor(win, `!${q(selector)}?.disabled`, `${selector} to be enabled`, 5_000);
  const result = await evaluate<string>(win, `(() => {
    const el = ${q(selector)};
    if (!el) return "not found";
    el.scrollIntoView({ block: "center", inline: "center" });
    const r = el.getBoundingClientRect();
    if (r.width === 0 || r.height === 0) return "not visible";
    const top = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
    if (!top || !(el === top || el.contains(top) || top.contains(el))) return "covered by " + (top ? top.className || top.tagName : "nothing");
    el.click();
    return "";
  })()`);
  if (result) throw new Error(`${result}: ${selector}`);
}

export async function text(win: Page, selector: string): Promise<string> {
  return evaluate<string>(win, `${q(selector)}?.textContent ?? ""`);
}

export async function fill(win: Page, selector: string, value: string): Promise<void> {
  const ok = await evaluate<boolean>(win, `(() => { const el = ${q(selector)}; if (!el) return false; const proto = el instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype; Object.getOwnPropertyDescriptor(proto, "value").set.call(el, ${JSON.stringify(value)}); el.dispatchEvent(new Event("input", { bubbles: true })); return true; })()`);
  if (!ok) throw new Error(`not found: ${selector}`);
}

export async function noHorizontalOverflow(win: Page, label: string): Promise<void> {
  // Boyut değişince innerWidth, resize olayından ve çizimden önce güncellenir.
  await nextFrames(win);
  const offenders = await evaluate<string[]>(win, `(() => { const nodes = [...document.querySelectorAll('.app, .main, .stage, .rail, .panel, .table-wrap, .settings-body, .resource-card, .kart, .operation-dialog')]; return nodes.filter((el) => el.clientWidth > 0 && el.scrollWidth > el.clientWidth + 1).map((el) => el.className + ':' + el.scrollWidth + '>' + el.clientWidth); })()`);
  expect(offenders.length === 0, `${label} horizontal overflow: ${offenders.join(", ")}`);
  // Pencere hiçbir yöne kaymaz; yalnız sayfa kayar.
  expect(await evaluate<boolean>(win, `${q(".app")}.scrollHeight <= ${q(".app")}.clientHeight + 1`), `${label}: the window itself can be scrolled`);
}

/** İki çizim karesi bekler: boyut izleyicileri ve rAF işleri o karelerde çalışır. */
export async function nextFrames(win: Page): Promise<void> {
  await evaluate(win, "new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve(true))))");
}

export async function screenshot(win: Page, name: string): Promise<void> {
  // Geçişler bitsin (dönen simge gibi sonsuz olanlar beklenmez); çizim DOM'dan bir kare geride olabilir.
  await evaluate(win, `Promise.all(document.getAnimations().filter((a) => a.effect?.getComputedTiming().endTime !== Infinity).map((a) => a.finished.catch(() => null))).then(() => true)`);
  await nextFrames(win);
  await win.screenshot(name);
}

export async function dismissToasts(win: Page): Promise<void> {
  await evaluate(win, `document.querySelectorAll('[data-testid="toast-dismiss"]').forEach((b) => b.click())`);
}

/**
 * openServer: kullanıcı gibi Sunucular ekranındaki karta basar. Ekranda değilse
 * önce oraya döner; sekmeden değil karttan açmak kart testid'lerini de sınar.
 */
export async function openServer(win: Page, target: string): Promise<void> {
  const card = `[data-testid="server-${target}"]`;
  if (!(await evaluate<boolean>(win, `Boolean(${q(card)})`))) await click(win, '[data-testid="rail-servers"]');
  await waitFor(win, q(card), `card ${target}`);
  await click(win, card);
}

/** Logolu sağlayıcı listesinden seçer. */
export async function pickProvider(win: Page, key: string) {
  await click(win, '[data-testid="server-provider"]');
  await click(win, `[data-testid="provider-${key}"]`);
}

export const press = (win: Page, testId: string, key: string) => evaluate(win, `${q(`[data-testid="${testId}"]`)}.dispatchEvent(new KeyboardEvent("keydown", { key: "${key}", bubbles: true, cancelable: true }))`);

/** Önce listeye dön: önceki sekmenin rozeti sayılmasın. */
export async function openHealthy(win: Page, target: string): Promise<void> {
  if (!(await evaluate<boolean>(win, `Boolean(${q('[data-testid="screen-servers"]')})`))) await click(win, '[data-testid="rail-servers"]');
  const card = `[data-testid="server-${target}"]`;
  await waitFor(win, q(card), `card ${target}`);
  await evaluate(win, `(() => {
    const watch = window.healthWatch = new MutationObserver(() => {
      if (${q('[data-testid="health"]')}?.textContent === "Healthy") watch.seen = true;
    });
    watch.observe(document, { childList: true, subtree: true, characterData: true });
  })()`);
  try {
    await click(win, card);
    await waitFor(win, "window.healthWatch.seen === true", `healthy pill for ${target}`);
  } finally {
    await evaluate(win, "(() => { window.healthWatch.disconnect(); delete window.healthWatch; })()");
  }
}

export function expect(cond: boolean, message: string): void {
  if (!cond) throw new Error(message);
}

/**
 * Köprü yöntemlerini `run` boyunca sahtesiyle değiştirir ve çağrıları
 * window.calls'a yazar. `stubs` bir JS nesnesidir: `{ Ad: (gerçek) => (...args) => değer }`;
 * null yalnız kaydeder.
 */
export async function withStubs(win: Page, stubs: string, run: () => Promise<void>): Promise<void> {
  await evaluate(win, `(() => {
    const go = window.go.bridge.Bridge;
    const original = {};
    window.calls = [];
    for (const [name, make] of Object.entries(${stubs})) {
      original[name] = go[name];
      const fn = make ? make(original[name]) : original[name];
      go[name] = async (...args) => { window.calls.push([name, ...args]); return fn(...args); };
    }
    window.restoreStubs = () => { Object.assign(go, original); delete window.calls; delete window.restoreStubs; };
  })()`);
  try {
    await run();
  } finally {
    await evaluate(win, "window.restoreStubs()");
  }
}

/** withStubs içinde: düğmeye basar ve o basışın bu çağrıyı yaptığını doğrular (args baştan karşılaştırılır). */
export async function clickCalls(win: Page, selector: string, method: string, ...args: (string | number | boolean)[]): Promise<void> {
  await evaluate(win, "void (window.calls.length = 0)");
  await click(win, selector);
  const wanted = JSON.stringify([method, ...args]);
  await waitFor(win, `window.calls.some((c) => JSON.stringify(c.slice(0, ${args.length + 1})) === ${JSON.stringify(wanted)})`, `${selector} calls ${wanted}`);
}

/** Bitmiş koşu numarası yeniden benimsenmez; her sahte koşu yenisini alır. */
export const freshRun = () => Date.now().toString(16).padStart(16, "0");

/** Komut konsola yazıldı, çalışmadı; satırı siler ve konsolu kapatır. */
export async function prepared(win: Page, line: string, server: string): Promise<void> {
  const input = id("console-input");
  await waitFor(win, `${q(input)}?.value === ${JSON.stringify(line)} && ${q(id("console-prompt"))}?.textContent.includes(${JSON.stringify(server + " ›")})`, `"${line}" prepared on ${server}`);
  await fill(win, input, "");
  await click(win, id("console-close"));
}
