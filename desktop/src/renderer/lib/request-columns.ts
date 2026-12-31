/** Eksenin üstü: 2, 4, 10, 20, 40, 100… içinden en küçük yeterli olan; ortadaki çizgi de tam sayı kalır. */
export function axisTop(max: number): number {
  for (let unit = 1; ; unit *= 10) for (const k of [2, 4, 10]) if (max <= k * unit) return k * unit;
}
