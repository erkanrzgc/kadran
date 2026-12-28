import type { Profile } from "../../bridge.ts";
import type { RecentRecords } from "../../hooks/useRecentRecords.ts";
import { useLanguage, useT } from "../../i18n/I18nProvider.tsx";
import { outcomeView } from "../../lib/chain.ts";
import { appOfTarget, mergeOperations } from "../../lib/fleet.ts";
import { relativeTime } from "../../lib/format.ts";
import { providerView } from "../../lib/providers.ts";
import { BrandTile } from "../BrandTile.tsx";

const ROWS = 6;

/** Sunucularda son yapılanlar; ne yapıldığı denetim kaydındaki adıyla. */
export function Activity({ recent, profiles, now }: { recent: RecentRecords; profiles: readonly Profile[]; now: number }) {
  const t = useT();
  const language = useLanguage();
  const operations = mergeOperations(recent.servers, ROWS);
  const unread = recent.failed.length > 0 ? <p className="meta" data-testid="overview-activity-unread">{t("overview.activity_unread", { count: recent.failed.length })}</p> : null;
  if (operations.length === 0) return unread ?? <p className="meta">{t(recent.loaded ? "fleet.no_operations" : "resource.loading")}</p>;
  return (
    <div className="ov-list" data-testid="overview-activity">
      {operations.map(({ server, record }) => {
        const profile = profiles.find((p) => p.target === server);
        const provider = providerView(profile?.provider ?? "");
        const out = outcomeView(record.outcome);
        return (
          <div className="ov-line" key={`${server}:${record.seq}`}>
            <BrandTile icon={provider.icon} color={provider.color} ink={provider.ink} size="xs" />
            <span className="ov-line-name"><span className="mono">{record.action}</span> <span className="cell-faint">{appOfTarget(record.target) || profile?.name}</span></span>
            <i className={`dot is-${out.tone}`} title={out.label} />
            <span className="ov-line-note">{relativeTime(record.ts, now, language)}</span>
          </div>
        );
      })}
      {unread}
    </div>
  );
}
