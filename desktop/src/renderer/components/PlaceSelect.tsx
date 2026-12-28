import { useT } from "../i18n/I18nProvider.tsx";
import type { Row } from "../lib/applications.ts";
import { PLATFORMS } from "../lib/providers.ts";

interface Props {
  rows: readonly Row[];
  value: string;
  onChange: (place: string) => void;
  testId: string;
}

/** Uygulamaların bulunduğu yerler: sunucular ve platformlar. */
export function PlaceSelect({ rows, value, onChange, testId }: Props) {
  const t = useT();
  const places = [...new Map(rows.map((row) => [row.place, row.platform ? PLATFORMS[row.platform].name : row.label]))];
  return (
    <select className="sel" aria-label={t("sites.place")} value={value} onChange={(e) => onChange(e.target.value)} data-testid={testId}>
      <option value="">{t("sites.all")}</option>
      {places.map(([place, label]) => <option key={place} value={place}>{label}</option>)}
    </select>
  );
}
