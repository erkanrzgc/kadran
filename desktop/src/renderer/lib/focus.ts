import type { FocusEvent } from "react";

/**
 * Odak bu öğenin dışına çıktı mı? Pencere arka plana geçince de blur gelir ama
 * odak yerinde kalır (document.activeElement değişmez): açık liste kapanmasın.
 */
export function focusLeft(event: FocusEvent<HTMLElement>): boolean {
  return event.target !== document.activeElement && !event.currentTarget.contains(event.relatedTarget);
}
