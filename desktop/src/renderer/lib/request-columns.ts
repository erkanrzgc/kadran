export interface Column {
  /** Sütunun ilk saniyesi kaç saniye önceydi. */
  ago: number;
  all: number;
  errors: number;
}

/** Saniye saniye gelen sayıları `step` saniyelik sütunlara toplar; en yeni sütun sondadır. */
export function columns(requests: readonly number[], errors: readonly number[], step: number): Column[] {
  const sum = (list: readonly number[], from: number) => list.slice(from, from + step).reduce((a, b) => a + b, 0);
  return Array.from({ length: Math.ceil(requests.length / step) }, (_, i) => ({
    ago: requests.length - i * step, all: sum(requests, i * step), errors: sum(errors, i * step),
  }));
}

/** Eksenin üstü: 2, 4, 10, 20, 40, 100… içinden en küçük yeterli olan; ortadaki çizgi de tam sayı kalır. */
export function axisTop(max: number): number {
  for (let unit = 1; ; unit *= 10) for (const k of [2, 4, 10]) if (max <= k * unit) return k * unit;
}
