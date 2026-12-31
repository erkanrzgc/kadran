import type { Translate } from "../i18n/I18nProvider.tsx";
import { errorText } from "./errors.ts";

/** Go tarafının hata kodları (desktop/internal/bridge/vynk.go). */
export const VYNK_ERRORS = ["missing", "locked", "denied", "expired", "not_found", "busy", "closed", "working", "unsupported", "installed", "not_managed", "download", "package", "in_use", "rolled_back", "disk", "failed"] as const;

/** Hata Vynk tarafından mı geldi? */
export const isVynkError = (err: unknown): boolean => errorText(err).startsWith("vynk:");

/** "vynk:<kod>" hatasını arayüzün dilinde söyler; bilinmeyen kod "failed" sayılır. */
export function vynkErrorText(t: Translate, err: unknown): string {
  const code = errorText(err).replace(/^vynk:/, "");
  return t(`vynk.error.${VYNK_ERRORS.find((known) => known === code) ?? "failed"}`);
}
