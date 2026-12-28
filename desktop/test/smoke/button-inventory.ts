/**
 * Arayüzdeki düğmelerin sayımı. Kaynaktaki her düğmenin bir adı vardır
 * (test/buttons.test.ts) ve duman testi her birine en az bir kez basar
 * (`unclicked`). Yeni düğme testsiz giremez.
 */
import { glob, readFile } from "node:fs/promises";
import { join } from "node:path";
import ts from "typescript";

import { evaluate, type Page } from "./page.ts";

const root = join(import.meta.dirname, "..", "..");
/** Kendisi <button> çizen ortak bileşenler: adı onları kullanan yer verir. */
const TAGS = new Set(["button", "NavButton", "RefreshButton"]);

export interface Button {
  where: string;
  /** data-testid; şablonlu adın ("card-edit-${target}") sabit başı. Adsızsa null. */
  id: string | null;
  prefix: boolean;
  /** Kutulu düğme (`btn`) ama içinde simge yok. */
  bare: boolean;
}

type Name = Pick<Button, "id" | "prefix"> | "forwarded";
const UNNAMED: Name = { id: null, prefix: false };

function nameOf(value: ts.Expression | undefined): Name {
  if (!value) return UNNAMED;
  if (ts.isStringLiteral(value) || ts.isNoSubstitutionTemplateLiteral(value)) return value.text ? { id: value.text, prefix: false } : UNNAMED;
  if (ts.isTemplateExpression(value)) return value.head.text ? { id: value.head.text, prefix: true } : UNNAMED;
  // `data-testid={testId}`, `{o.testId}`: ad, bileşeni kullanan yerde sayılır.
  if (ts.isIdentifier(value) && value.text === "testId") return "forwarded";
  if (ts.isPropertyAccessExpression(value) && value.name.text === "testId") return "forwarded";
  return UNNAMED;
}

function elementName(node: ts.JsxOpeningLikeElement): Name {
  for (const attr of node.attributes.properties) {
    if (!ts.isJsxAttribute(attr) || !["data-testid", "testId"].includes(attr.name.getText())) continue;
    const init = attr.initializer;
    if (init && ts.isStringLiteral(init)) return nameOf(init);
    return nameOf(init && ts.isJsxExpression(init) ? init.expression : undefined);
  }
  return UNNAMED;
}

/** Kaynaktaki düğmeler: <button>, ortak düğme bileşenleri ve Segmented seçenekleri (`{ testId: … }`). */
export async function sourceButtons(): Promise<Button[]> {
  const found: Button[] = [];
  for await (const file of glob("src/renderer/**/*.tsx", { cwd: root })) {
    const source = ts.createSourceFile(file, await readFile(join(root, file), "utf8"), ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
    const add = (node: ts.Node, name: Name): void => {
      if (name === "forwarded") return;
      const element = node.parent;
      const bare = ts.isJsxElement(element) && ts.isJsxOpeningElement(node) && /className=[^>]*["' ]btn[ "']/.test(node.getText()) && !/<(LineIcon|Brand\w+)\b/.test(element.getText());
      found.push({ bare, where: `${file.replaceAll("\\", "/")}:${source.getLineAndCharacterOfPosition(node.getStart()).line + 1}`, ...name });
    };
    const visit = (node: ts.Node): void => {
      if ((ts.isJsxOpeningElement(node) || ts.isJsxSelfClosingElement(node)) && TAGS.has(node.tagName.getText())) add(node, elementName(node));
      if (ts.isPropertyAssignment(node) && node.name.getText() === "testId") add(node, nameOf(node.initializer));
      ts.forEachChild(node, visit);
    };
    visit(source);
  }
  return found;
}

/** Basılan her düğmenin adı sayfada birikir; betikle basılan (`el.click()`) da sayılır. */
export async function recordClicks(win: Page): Promise<void> {
  await evaluate(win, `(() => {
    window.clickedButtons = new Set();
    document.addEventListener("click", (e) => {
      const name = e.target instanceof Element ? e.target.closest("button")?.dataset.testid : undefined;
      if (name) window.clickedButtons.add(name);
    }, true);
  })()`);
}

/** Yolculuk boyunca hiç basılmamış düğmeler. */
export async function unclicked(win: Page): Promise<string[]> {
  const clicked = await evaluate<string[]>(win, "[...window.clickedButtons]");
  return (await sourceButtons())
    .filter(({ id, prefix }) => id !== null && !clicked.some((name) => (prefix ? name.startsWith(id) : name === id)))
    .map(({ where, id }) => `${id} (${where})`);
}
