import { useFleetResources } from "../hooks/useFleetResources.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import type { FleetCard } from "../lib/fleet.ts";
import { humanDuration, versionLabel } from "../lib/format.ts";
import { providerView } from "../lib/providers.ts";
import { UsageRings } from "./Gauge.tsx";
import { LineIcon, type LineIconName } from "./LineIcon.tsx";
import type { ServerView } from "./ServerPage.tsx";

const METER_POLL_MS = 5_000;

/** Sunucunun açılış sayfasındaki sağ sütun: yük, bölümlere geçiş ve künye. */
export function ServerSide({ card, onNavigate }: { card: FleetCard; onNavigate: (view: ServerView) => void }) {
  const t = useT();
  const { target, provider = "" } = card.profile;
  const meter = useFleetResources(card.state === "ready" ? [target] : [], METER_POLL_MS).get(target);
  const { status } = card;
  const link = (view: ServerView, icon: LineIconName, key: string, note: string) => (
    <button type="button" className="side-link" onClick={() => onNavigate(view)} data-testid={`side-${view}`}>
      <LineIcon name={icon} /><span>{t(key)}</span><LineIcon name="next" size={12} /><span className="side-note">{note}</span>
    </button>
  );
  const facts: ReadonlyArray<readonly [string, string]> = [
    [t("fleet.provider"), providerView(provider).name],
    [t("sub.system"), status?.host?.os ?? ""],
    [t("sub.uptime"), meter?.uptime == null ? "" : humanDuration(meter.uptime)],
    [t("sub.version"), status ? versionLabel(status.daemon_version) : ""],
  ];
  return (
    <aside className="side" aria-label={t("sub.side")} data-testid="server-side">
      {meter ? <section><h2 className="section-title">{t("sub.usage")}</h2><UsageRings meter={meter} /></section> : null}
      <section className="side-links">
        {link("apps", "layers", "sub.apps", card.appCount === null ? "" : String(card.appCount))}
        {link("alarms", "bell", "sub.alarms", card.alarmCount === null ? "" : card.alarmCount === 0 ? t("sub.no_alarms") : String(card.alarmCount))}
        {link("backups", "archive", "sub.backups", "")}
        {link("audit", "shield", "sub.audit", "")}
      </section>
      <section>
        <h2 className="section-title">{t("sub.details")}</h2>
        <dl className="side-facts">{facts.filter(([, value]) => value !== "").map(([label, value]) => <div key={label}><dt>{label}</dt><dd title={value}>{value}</dd></div>)}</dl>
      </section>
    </aside>
  );
}
