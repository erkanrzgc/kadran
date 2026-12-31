import { useT } from "../i18n/I18nProvider.tsx";
import { alarmTitle } from "../lib/auto-deploy.ts";
import { WATCHED, watchState, type WatchGroup } from "../lib/alarm-kinds.ts";
import type { FleetCard } from "../lib/fleet.ts";
import { channelRow, CHANNELS } from "../lib/integrations.ts";
import { providerView } from "../lib/providers.ts";
import { BrandTile } from "./BrandTile.tsx";
import { LineIcon, type LineIconName } from "./LineIcon.tsx";

const GROUPS = [["apps", "layers"], ["data", "database"], ["server", "server"]] as const satisfies readonly (readonly [WatchGroup, LineIconName])[];

function Group({ group, icon, cards }: { group: WatchGroup; icon: LineIconName; cards: readonly FleetCard[] }) {
  const t = useT();
  return (
    <article className="kart watch-card" data-testid={`watch-${group}`}>
      <div className="kart-bas"><LineIcon name={icon} /><span className="kart-ad"><span>{t(`watch.${group}`)}</span></span></div>
      <div className="kart-ic">
        {WATCHED[group].map((kind) => {
          const { text, tone, count, version } = watchState(kind, cards);
          return (
            <div className="backup-line" key={kind.id} data-testid={`watch-kind-${kind.id}`} data-state={tone}>
              <LineIcon name={tone === "ok" ? "check" : tone === "bad" ? "alert" : "info"} size={14} />
              <span className="ov-line-name">{alarmTitle(kind.id, t)}</span>
              <span className={`is-${tone}`}>{t(text, { count, total: cards.length, version })}</span>
            </div>
          );
        })}
      </div>
    </article>
  );
}

/** Bir sunucunun alarmları nereye yolladığı; okunamayan durum "hiçbir yere" sayılmaz. */
function Delivery({ card }: { card: FleetCard }) {
  const t = useT();
  const rows = CHANNELS.map((channel) => ({ channel, row: channelRow(card, channel) }));
  const active = rows.filter(({ row }) => row.state === "ok");
  const failed = rows.filter(({ row }) => row.state === "failed");
  const first = rows[0]!.row;
  const known = rows.some(({ row }) => ["ok", "failed", "off"].includes(row.state));
  const view = providerView(card.profile.provider ?? "");
  return (
    <div className="backup-line" data-testid={`watch-delivery-${card.profile.target}`}>
      <BrandTile icon={view.icon} color={view.color} ink={view.ink} size="xs" />
      <span className="ov-line-name">{card.profile.name}</span>
      {active.map(({ channel }) => <img className="watch-channel" key={channel} src={`./logos/${channel}.svg`} alt={channel} title={channel} width={16} height={16} />)}
      {failed.length > 0 ? <span className="is-warn">{t("watch.delivery_failed", { count: failed.length })}</span>
        : active.length === 0 ? <span className={known ? "is-warn" : "cell-faint"}>{t(known ? "watch.nowhere" : first.text)}</span> : null}
    </div>
  );
}

/** Alarm yokken de sayfanın anlattığı: neyin izlendiği ve haberin nereye gittiği. */
export function AlarmWatch({ cards, onIntegrations }: { cards: readonly FleetCard[]; onIntegrations: () => void }) {
  const t = useT();
  if (cards.length === 0) return null;
  return (
    <section className="watch" aria-label={t("watch.title")}>
      <h2 className="watch-title">{t("watch.title")}</h2>
      <div className="izgara">
        {GROUPS.map(([group, icon]) => <Group key={group} group={group} icon={icon} cards={cards} />)}
        <article className="kart watch-card" data-testid="watch-delivery">
          <div className="kart-bas"><LineIcon name="bell" /><span className="kart-ad"><span>{t("watch.delivery")}</span></span></div>
          <div className="kart-ic">{cards.map((card) => <Delivery key={card.profile.target} card={card} />)}</div>
          <div className="kart-alt head-actions"><button type="button" className="btn btn-ghost" onClick={onIntegrations} data-testid="watch-integrations"><LineIcon name="puzzle" />{t("nav.integrations")}</button></div>
        </article>
      </div>
    </section>
  );
}
