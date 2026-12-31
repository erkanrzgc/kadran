import { type ReactNode, useEffect, useState } from "react";

import { useAppearance } from "../appearance/AppearanceProvider.tsx";
import type { Profile } from "../bridge.ts";
import { FleetResults } from "../components/FleetResults.tsx";
import { LineIcon } from "../components/LineIcon.tsx";
import { Segmented } from "../components/Segmented.tsx";
import { ShareList, type ShareRow } from "../components/ShareList.tsx";
import { Tile } from "../components/Tile.tsx";
import { HourBars } from "../components/HourBars.tsx";
import { LiveArea } from "../components/LiveArea.tsx";
import { Panel } from "../components/Panel.tsx";
import { PageHead } from "../components/PageHead.tsx";
import { Th } from "../components/Th.tsx";
import { useHistory } from "../hooks/useHistory.ts";
import { useTraffic } from "../hooks/useTraffic.ts";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import type { FleetCard } from "../lib/fleet.ts";
import { decimal, formatCount, percentNumber, relativeTime } from "../lib/format.ts";
import { hourSlots } from "../lib/history.ts";
import { codeClass, duration, LONGEST_US, summary, type Traffic, type TrafficView } from "../lib/traffic.ts";

const POLL_MS = 2_000;

const CODE_TONE = { success: "ok", redirect: "muted", client: "warn", server: "bad", other: "muted" } as const;

export interface TrafficFocus { target: string; app: string }

interface Props {
  /** Uygulama ayrıntısından gelindiyse seçili gelen. */
  focus: TrafficFocus | null;
  profiles: readonly Profile[];
  cards: readonly FleetCard[];
  /** Sunucu adına göre: konsoldan giriş ya da çıkış yapılınca artar. */
  sessions: Readonly<Record<string, number>>;
  onLogin: (name: string) => void;
  onServers: () => void;
}

function Tiles({ traffic }: { traffic: Traffic }) {
  const t = useT();
  const language = useLanguage();
  const s = summary(traffic);
  const n = (value: number) => formatCount(value, language);
  const time = (us: number | null) => (us === null ? "—" : duration(us, language));
  return (
    <div className="well"><div className="res-tiles" data-testid="traffic-tiles">
      <Tile label={t("traffic.per_second")} value={decimal(s.perSecond, 1, language)} testId="traffic-rate">
        <span className="res-sub">{t("traffic.total", { count: n(s.total), peak: n(s.peak) })}</span>
      </Tile>
      <Tile label={t("traffic.error_rate")} value={s.errorRate === null ? "—" : t("unit.percent", { value: percentNumber(s.errorRate, language) })} {...(s.serverErrors > 0 ? { tone: "bad" as const } : {})} testId="traffic-errors">
        <span className="res-sub">{t("traffic.error_detail", { server: n(s.serverErrors), client: n(s.clientErrors) })}</span>
      </Tile>
      <Tile label={t("traffic.answer_time")} value={time(s.averageUs)} testId="traffic-time">
        <span className="res-sub">{s.p95Us !== null && s.p95Us > LONGEST_US ? t("traffic.p95_long") : t("traffic.p95", { time: time(s.p95Us) })}</span>
      </Tile>
      <Tile label={t("traffic.streams")} value={n(traffic.streams)} testId="traffic-streams">
        <span className="res-sub">{t("traffic.streams_detail")}</span>
      </Tile>
    </div></div>
  );
}

const DAY_UNREAD = { loading: "resource.loading", ready: "resource.loading", failed: "history.failed", signin: "history.signin", unsupported: "traffic.day_old" } as const;

/** Son 24 saat, saat saat (K-218). Sunucu saklar: uygulama kapalıyken gelen istekler de burada. */
function Day({ target, app, revision }: { target: string; app: string; revision: number }) {
  const t = useT();
  const { state, history } = useHistory(target, app, 24, revision);
  return (
    <Panel icon="clock" title={t("traffic.day")} testId="traffic-day" state={state}>
      {history ? <HourBars slots={hourSlots(history)} testId="traffic-hours" /> : <p className="meta">{t(DAY_UNREAD[state])}</p>}
      {history ? <p className="meta">{t("traffic.day_hint")}</p> : null}
    </Panel>
  );
}

function Lists({ traffic, app, visitors }: { traffic: Traffic; app: string; visitors: ReactNode }) {
  const t = useT();
  const language = useLanguage();
  const n = (value: number) => formatCount(value, language);
  const pages = traffic.pages.map<ShareRow>((p) => ({
    key: `${p.app} ${p.path}`, label: <span className="mono" title={p.path}>{p.path === "other" ? t("traffic.other_pages") : p.path}</span>, note: app ? "" : p.app, count: p.count, value: n(p.count),
  }));
  const codes = traffic.codes.map<ShareRow>(({ code, count }) => ({
    key: String(code), label: <span className="mono">{code}</span>, note: t(`traffic.code.${codeClass(code)}`), count, value: n(count), tone: CODE_TONE[codeClass(code)],
  }));
  if (traffic.otherCodes > 0) codes.push({ key: "other", label: t("traffic.other_codes"), count: traffic.otherCodes, value: n(traffic.otherCodes) });
  const apps = traffic.apps.map<ShareRow>((a) => ({
    key: a.app, label: <strong>{a.app}</strong>, note: a.errors > 0 ? t("traffic.app_errors", { count: n(a.errors) }) : "", count: a.count, value: n(a.count), ...(a.errors > 0 ? { tone: "warn" as const } : {}),
  }));
  return (
    <div className="traffic-lists">
      <div>
        <Panel icon="list" title={t("traffic.pages")}><ShareList rows={pages} empty={t("traffic.no_pages")} testId="traffic-pages" /></Panel>
        {visitors}
      </div>
      <div>
        <Panel icon="activity" title={t("traffic.codes")}><ShareList rows={codes} empty={t("traffic.no_requests")} testId="traffic-codes" /></Panel>
        {app ? null : <Panel icon="layers" title={t("traffic.by_app")}><ShareList rows={apps} empty={t("traffic.no_requests")} testId="traffic-apps" /></Panel>}
      </div>
    </div>
  );
}

function Visitors({ traffic, app, live, shown, onShow }: { traffic: Traffic; app: string; live: boolean; shown: boolean; onShow: (on: boolean) => void }) {
  const t = useT();
  const language = useLanguage();
  const toggle = <Segmented label={t("traffic.visitor_ips")} value={shown ? "on" : "off"} onChange={(v) => onShow(v === "on")}
    options={[{ value: "on", label: t("traffic.show"), testId: "traffic-ips-on" }, { value: "off", label: t("traffic.hide"), testId: "traffic-ips-off" }]} />;
  return (
    <Panel icon="globe" title={t("traffic.visitors")} note={shown ? t("traffic.address_hint") : undefined} actions={toggle} flush>
      {!shown || traffic.visitors.length === 0 ? <p className="meta" data-testid="traffic-visitors-empty">{t(!shown ? "traffic.hidden" : live ? "traffic.no_visitors" : "traffic.visitors_unread")}</p> : (
        <div className="table-wrap"><table className="data-table stack-table" data-testid="traffic-visitors">
          <thead><tr><Th icon="globe" label={t("traffic.col_address")} />{app ? null : <Th icon="layers" label={t("traffic.col_app")} />}<Th icon="activity" label={t("traffic.requests")} /><Th icon="clock" label={t("traffic.col_seen")} /></tr></thead>
          <tbody>{traffic.visitors.map((v) => (
            <tr key={`${v.app} ${v.ip}`} data-testid="traffic-visitor">
              <td className="cell-name mono">{v.ip}</td>
              {app ? null : <td>{v.app}</td>}
              <td className="mono">{formatCount(v.count, language)}</td>
              <td className="cell-dim">{relativeTime(new Date(v.seen * 1000).toISOString(), traffic.at, language)}</td>
            </tr>
          ))}</tbody>
        </table></div>
      )}
    </Panel>
  );
}

/** Okunamıyorsa nedeni ve düğmesi: eski sunucu, oturum, ulaşılamayan sunucu. */
function Unread({ view, profile, waiting, onLogin, onServers }: { view: TrafficView; profile: Profile | undefined; waiting: boolean } & Pick<Props, "onLogin" | "onServers">) {
  const reason = view.state === "signin" ? "totp" : view.state === "failed" ? "unreachable" : null;
  return (
    <FleetResults id="traffic" icon="activity" empty={view.state === "unsupported" ? "traffic.unsupported" : "traffic.no_servers"} rows={0} loading={waiting || (profile !== undefined && view.state === "loading")}
      unread={profile && reason ? [{ target: profile.target, name: profile.name, reason }] : []} onLogin={onLogin} onServers={onServers}>{null}</FleetResults>
  );
}

/** Canlı trafik (K-180): seçilen sunucunun son dakikası. */
export function TrafficScreen({ focus, profiles, cards, sessions, onLogin, onServers }: Props) {
  const t = useT();
  const language = useLanguage();
  const { appearance, update } = useAppearance();
  const [target, setTarget] = useState(focus?.target ?? "");
  const [picked, setPicked] = useState(focus?.app ?? "");
  // Sunucu seçilmediyse ilk hazır olan. Bir kez seçilir ve kalır: başka bir sunucu
  // hazır olunca sayfa ona atlamaz.
  const chosen = cards.find((c) => c.profile.target === target);
  const waiting = !chosen && cards.some((c) => c.state === "loading");
  const card = chosen ?? cards.find((c) => c.state === "ready") ?? (waiting ? undefined : cards[0]);
  const profile = card?.profile;
  const pin = chosen ? undefined : profile?.target;
  useEffect(() => {
    if (pin === undefined) return;
    setTarget(pin);
    setPicked("");
  }, [pin]);
  const apps = card?.apps?.apps.flatMap((a) => (a.spec ? [a.spec.app_id] : [])) ?? [];
  // Silinen uygulamanın seçimi bütün uygulamalara dönmez: başka sayılar onunmuş gibi görünürdü.
  const app = chosen ? picked : "";
  const gone = app !== "" && !!card?.apps && !apps.includes(app);
  const shown = appearance.visitorIps;
  const view = useTraffic(gone ? null : (profile?.target ?? null), app, shown, POLL_MS, sessions[profile?.name ?? ""] ?? 0);
  const { traffic, state, readAt } = view;
  return (
    <div className="screen" data-testid="screen-traffic" data-state={state}>
      <PageHead icon="activity" title={t("nav.traffic")} note={t("traffic.subtitle")}>
        {profile ? (
          <div className="head-actions traffic-pick">
            <select className="sel" aria-label={t("fleet.col_server")} value={profile.target} onChange={(e) => { setTarget(e.target.value); setPicked(""); }} data-testid="traffic-server">
              {profiles.map((p) => <option key={p.target} value={p.target}>{p.name}</option>)}
            </select>
            <select className="sel" aria-label={t("traffic.col_app")} value={app} onChange={(e) => setPicked(e.target.value)} data-testid="traffic-app">
              <option value="">{t("traffic.all_apps")}</option>
              {(app && !apps.includes(app) ? [app, ...apps] : apps).map((name) => <option key={name} value={name}>{name}</option>)}
            </select>
          </div>
        ) : null}
      </PageHead>
      {gone ? <p className="fleet-note" role="status" data-testid="traffic-gone"><LineIcon name="alert" />{t("traffic.app_gone", { app })}</p> : traffic === null ? <Unread view={view} profile={profile} waiting={waiting} onLogin={onLogin} onServers={onServers} /> : (
        <>
          {state === "failed" ? <p className="fleet-note" role="status" data-testid="traffic-stale"><LineIcon name="alert" />{t("traffic.stale", { age: relativeTime(new Date(readAt!).toISOString(), Date.now(), language) })}</p> : null}
          <Tiles traffic={traffic} />
          <Panel icon="activity" title={t("traffic.chart")} actions={state === "live" ? <span className="res-live" data-testid="traffic-live"><i className="live-dot is-on" aria-hidden="true" />{t("res.live")}</span> : null}>
            <LiveArea requests={traffic.requests} errors={traffic.errors} testId="traffic-chart" size="lg" />
          </Panel>
          <Day target={profile!.target} app={app} revision={sessions[profile!.name] ?? 0} />
          <Lists traffic={traffic} app={app} visitors={<Visitors traffic={traffic} app={app} live={state === "live"} shown={shown} onShow={(visitorIps) => update({ visitorIps })} />} />
          <p className="meta">{t("traffic.hint")}</p>
        </>
      )}
    </div>
  );
}
