import { useFleetResources } from "../hooks/useFleetResources.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import type { FleetCard } from "../lib/fleet.ts";
import { humanDuration, versionLabel } from "../lib/format.ts";
import { providerView } from "../lib/providers.ts";
import { securityView } from "../lib/security.ts";
import { UsageRings } from "./Gauge.tsx";

const METER_POLL_MS = 5_000;

/** Sunucunun açılış sayfasındaki sağ sütun: yük, bölümlere geçiş ve künye. */
export function ServerSide({ card }: { card: FleetCard }) {
  const t = useT();
  const { target, provider = "" } = card.profile;
  const meter = useFleetResources(card.state === "ready" ? [target] : [], METER_POLL_MS).get(target);
  const { status } = card;
  const safe = securityView(card);
  const n = (value: number | null) => (value === null ? t("security.unknown") : String(value));
  const guard: ReadonlyArray<readonly [string, string, string?]> = safe.state !== "ready" ? [] : [
    [t("security.rejected"), n(safe.rejected)],
    [t("security.banned"), safe.fail2ban === "running" ? n(safe.banned) : t(`security.fail2ban.${safe.fail2ban}`), safe.fail2ban === "running" ? "" : "is-warn"],
    [t("security.security_updates"), n(safe.securityUpdates), safe.securityUpdates ? "is-warn" : ""],
    [t("side.restart"), t(safe.reboot ? "side.restart_needed" : "side.restart_no"), safe.reboot ? "is-warn" : ""],
  ];
  const facts: ReadonlyArray<readonly [string, string]> = [
    [t("fleet.provider"), providerView(provider).name],
    [t("sub.system"), status?.host?.os ?? ""],
    [t("sub.uptime"), meter?.uptime == null ? "" : humanDuration(meter.uptime)],
    [t("sub.version"), status ? versionLabel(status.daemon_version) : ""],
  ];
  return (
    <aside className="side" aria-label={t("sub.side")} data-testid="server-side">
      {meter ? <section><h2 className="section-title">{t("sub.usage")}</h2><UsageRings meter={meter} /></section> : null}
      {guard.length > 0 ? <section><h2 className="section-title">{t("nav.security")}</h2>
        <dl className="side-facts">{guard.map(([label, value, tone]) => <div key={label}><dt>{label}</dt><dd className={tone}>{value}</dd></div>)}</dl>
      </section> : null}
      <section>
        <h2 className="section-title">{t("sub.details")}</h2>
        <dl className="side-facts">{facts.filter(([, value]) => value !== "").map(([label, value]) => <div key={label}><dt>{label}</dt><dd title={value}>{value}</dd></div>)}</dl>
      </section>
    </aside>
  );
}
