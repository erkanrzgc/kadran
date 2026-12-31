import { quoteWord, validCommand } from "./app-jobs.ts";
import { fromStore } from "./applications.ts";
import { readableHost } from "./builds.ts";
import { APP_NAME, AUTO_DOMAIN } from "./catalog.ts";
import type { AppSpec } from "./types.ts";

/** Sunucunun sınırı: önizleme adının eki uygulama adına sığmalı (internal/api/previews.go). */
const MAX_NAME = 27;
const MAX_PATTERN = 255;

/** Önizleme yalnız GitHub ya da GitLab deposundan derlenen uygulamada açılır; mağaza, imaj ve önizlemenin kendisi değil. */
export function canPreview(spec: AppSpec): boolean {
  return readableHost(spec.git_host) && !spec.image && !spec.preview_of && !fromStore(spec.git_repo, spec.git_branch) && spec.app_id.length <= MAX_NAME;
}

/** "off" komutta kapatmak demektir; o adlı dal için desen yazılamaz. */
export function validPattern(pattern: string): boolean {
  return pattern !== "off" && !pattern.startsWith("-") && pattern.length <= MAX_PATTERN && validCommand(pattern);
}

/** Boş alan adı ücretsiz deneme adresidir. */
export function previewLine(id: string, pattern: string, domain: string): string {
  if (!APP_NAME.test(id) || !validPattern(pattern)) throw new Error("invalid preview");
  return `app update -previews ${quoteWord(pattern)} -preview-domain ${domain || AUTO_DOMAIN} ${id}`;
}

export function previewsOffLine(id: string): string {
  if (!APP_NAME.test(id)) throw new Error("invalid preview");
  return `app update -previews off ${id}`;
}

/** Asıl uygulamada olup önizlemelere verilmemiş değişkenler. */
export function missingEnv(spec: AppSpec): string[] {
  return Object.keys(spec.env).filter((key) => !spec.previews?.env_keys.includes(key)).sort();
}
