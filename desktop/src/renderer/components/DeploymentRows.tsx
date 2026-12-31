import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { formatTime, humanDuration, relativeTime } from "../lib/format.ts";
import { fromImage } from "../lib/applications.ts";
import type { Deployment } from "../lib/overview.ts";
import { AppIcon } from "../components/AppIcon.tsx";
import { SourceTile } from "./BrandTile.tsx";
import { ReleaseState } from "./ReleaseState.tsx";

interface Props {
  items: readonly Deployment[];
  now: number;
  onOpen: (key: string) => void;
}

/** Dağıtım satırları: uygulama, commit, durum ve zaman. Satır uygulamayı açar. */
export function DeploymentRows({ items, now, onOpen }: Props) {
  const t = useT();
  const language = useLanguage();
  return (
    <div className="dep-rows">
      {items.map(({ row, release }, i) => (
        <button type="button" className="dep-row" key={`${row.key}:${release.time}:${i}`} onClick={() => onOpen(row.key)} data-testid="deployment-row" data-name={row.name} data-place={row.place}>
          <AppIcon row={row} size="sm" />
          <span className="dep-app"><strong>{row.name}</strong><span>{row.label}</span></span>
          <span className="dep-commit" title={release.commit || undefined}>
            {release.commit ? <><SourceTile image={fromImage(row.app)} host={row.app?.host} size="xs" /><span className={row.platform ? undefined : "mono"} dir="auto">{release.commit}</span></> : null}
          </span>
          <ReleaseState state={release.state} />
          <span className="dep-time">
            <time dateTime={release.time} title={formatTime(release.time, language)}>{relativeTime(release.time, now, language)}</time>
            {release.took ? <span>{t("deployments.took", { time: humanDuration(release.took) })}</span> : null}
          </span>
        </button>
      ))}
    </div>
  );
}
