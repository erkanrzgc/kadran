/** Bakım ve hata sayfaları (K-220): konsola yazılan satırlar. Sayfayı sunucu kurar; buradan yalnız iki kısa metin gider. */

import { MAX_COMMAND, quoteWord } from "./app-jobs.ts";
import type { SitePages } from "./types.ts";

export type PageKind = "maintenance" | "error";
export interface PageText { title: string; text: string }

/** Sunucunun sınırları (internal/proxydrv/pages.go). */
export const MAX_TITLE = 80;
export const MAX_TEXT = 400;

const printable = /^[\p{L}\p{M}\p{N}\p{P}\p{S} ]*$/u;
const appName = /^[a-z][a-z0-9-]*$/;

export const pageOf = (pages: SitePages, kind: PageKind): PageText =>
  kind === "error" ? { title: pages.error_title, text: pages.error_text } : { title: pages.maintenance_title, text: pages.maintenance_text };

/** Metin başlıksız olamaz; ikisi de boşsa sayfa kaldırılır. */
export function validPage({ title, text }: PageText): boolean {
  if (title.trim() === "") return title === "" && text === "";
  return printable.test(title) && printable.test(text) && [...title].length <= MAX_TITLE && [...text].length <= MAX_TEXT
    && new TextEncoder().encode(quoteWord(title) + quoteWord(text)).length <= MAX_COMMAND;
}

const checked = (id: string) => {
  if (!appName.test(id)) throw new Error("invalid app");
  return id;
};

export function maintenanceLine(id: string, on: boolean): string {
  return `app update -maintenance${on ? "" : "=false"} ${checked(id)}`;
}

export function pageLine(id: string, kind: PageKind, page: PageText): string {
  if (!validPage(page)) throw new Error("invalid page");
  const flag = (name: "title" | "text", value: string) => `-${kind}-${name}${value === "" ? "=" : ` ${quoteWord(value)}`}`;
  return `app update ${flag("title", page.title)} ${flag("text", page.text)} ${checked(id)}`;
}
