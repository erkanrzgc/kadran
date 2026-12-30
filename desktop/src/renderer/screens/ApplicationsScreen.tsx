import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import type { Profile } from "../bridge.ts";
import { useNarrow } from "../hooks/useNarrow.ts";
import { AppIcon, PlaceLabel } from "../components/AppIcon.tsx";
import { LineIcon } from "../components/LineIcon.tsx";
import { Notices } from "../components/Notices.tsx";
import { RefreshButton } from "../components/RefreshButton.tsx";
import { fleetMarks } from "../lib/auto-deploy.ts";
import { AutoDeployMark } from "../components/AutoDeploy.tsx";
import type { FleetCard } from "../lib/fleet.ts";
import type { Inventory } from "../hooks/useApplications.ts";
import { useInventory } from "../hooks/useInventory.ts";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { previewsOf, tone, visibleRows, type Row } from "../lib/applications.ts";
import { relativeTime } from "../lib/format.ts";
import { PLATFORMS, type Platform } from "../lib/providers.ts";
import { ApplicationDetail } from "./ApplicationDetail.tsx";
import { PageHead } from "../components/PageHead.tsx";

interface Props {
  /** Başka bir sayfada seçilen uygulama. */
  focus: string | null;
  profiles: readonly Profile[];
  cards: readonly FleetCard[];
  prepare: (name: string, line: string) => void;
  onLogin: (name: string) => void;
  onServers: () => void;
  onStore: () => void;
  onSettings: (target: string, app: string) => void;
  onTraffic: (target: string, app: string) => void;
  platforms: readonly Platform[];
  onPlatform: (platform: Platform) => void;
}
type Data = Inventory;

function Feedback({ data, onLogin }: { data: Data; onLogin: Props["onLogin"] }) {
  const t = useT();
  const { login, down, ops, problems } = data;
  return <>
    {!!login.length && <div className="fleet-note" data-testid="fleet-apps-empty" role="status">
      <span>{t("sites.login", { names: login.map(p => p.name).join(", "), count: login.length })}</span>
      {login.map(p => <button key={p.target} className="btn btn-ghost" data-testid={`login-${p.target}`} onClick={() => onLogin(p.name)}>
        <LineIcon name="lock" />{t("sites.signIn", { name: p.name })}</button>)}
    </div>}
    {!!down.length && <p className="fleet-note" role="status">{t("sites.down", { names: down.map(p => p.name).join(", ") })}</p>}
    {!!problems.length && <p className="fleet-note" role="status">{problems.map(k => t(k)).join(" ")}</p>}
    {data.site.offline && <p className="fleet-note" role="status" data-testid="sites-offline">{t("sites.offline")}</p>}
    {!!ops.notices.length && <Notices notices={ops.notices} id="sites-result" />}
  </>;
}

function List({ rows, selected, site, select, cards }: {
  cards: readonly FleetCard[];
  rows: Row[]; selected?: Row; site: Data["site"]; select: (row: Row, open: boolean) => void;
}) {
  const t = useT();
  const lang = useLanguage();
  const mark = fleetMarks(cards);
  function move(event: KeyboardEvent<HTMLButtonElement>, i: number) {
    const d = event.key === "ArrowDown" ? 1 : event.key === "ArrowUp" ? -1 : 0;
    if (!d) return;
    event.preventDefault();
    const next = rows[i + d];
    if (!next) return;
    select(next, false);
    const el = d > 0 ? event.currentTarget.nextElementSibling : event.currentTarget.previousElementSibling;
    if (el instanceof HTMLElement) el.focus();
  }
  return <div className="sites-list" data-testid="fleet-apps">
    {rows.map((row, i) => {
      const age = row.last ? relativeTime(row.last.time, site.now, lang) : "—";
      const state = tone(row, site.checks.get(row.key));
      return <button className="sites-row" key={row.key} data-key={row.key} data-testid="fleet-app-row"
        data-place={row.place} data-name={row.name} aria-pressed={selected?.key === row.key}
        onKeyDown={e => move(e, i)} onClick={() => select(row, true)}>
        <AppIcon row={row} />
        <span className="sites-row-label"><strong title={row.name}>{row.name}</strong>
          <span className="meta"><PlaceLabel row={row} /></span>
          {row.app?.previewOf && <span className="badge is-muted" title={row.app.branch}><LineIcon name="branch" size={13} />{row.app.branch}</span>}
          <AutoDeployMark mark={mark(row)} />
          {row.asleep && <span className="badge is-muted">{t("sites.asleep")}</span>}
          {row.seen && <span className="meta">{t("sites.seen", { age: relativeTime(row.seen, site.now, lang) })}</span>}
        </span>
        <span className="sites-age meta">
          {row.locked && <LineIcon name="lock" size={13} />}
          <i className={"dot is-" + state} role="img" aria-label={t(row.asleep ? "sites.asleep" : `sites.${state}`)} />
          <time title={t("sites.last")}>{age}</time>
        </span>
      </button>;
    })}
  </div>;
}

function useFilters(props: Props, data: Data) {
  const t = useT();
  const [search, setSearch] = useState("");
  const [place, setPlace] = useState("");
  const places = [
    ...props.profiles.map(p => ({ id: "server:" + p.target, label: p.name })),
    ...props.platforms.map(id => ({ id, label: PLATFORMS[id].name })),
  ];
  const active = places.some(p => p.id === place) ? place : "";
  const rows = visibleRows(data.rows, data.site.checks, search, active);
  const controls = <div className="sites-filters">
    <label><LineIcon name="search" size={15} /><input type="search" className="field" data-testid="sites-search"
      aria-label={t("sites.search")} placeholder={t("sites.search")} value={search} onChange={e => setSearch(e.target.value)} /></label>
    <select className="sel" aria-label={t("sites.place")} data-testid="sites-place" value={active} onChange={e => setPlace(e.target.value)}>
      <option value="">{t("sites.all")}</option>
      {places.map(p => <option key={p.id} value={p.id}>{p.label}</option>)}
    </select>
  </div>;
  return { controls, rows };
}

export function ApplicationsScreen(props: Props) {
  const t = useT();
  const data = useInventory();
  const { controls, rows } = useFilters(props, data);
  const [key, setKey] = useState(props.focus ?? "");
  const [detail, setDetail] = useState(props.focus !== null);
  const narrow = useNarrow();
  const root = useRef<HTMLDivElement>(null);
  const selected = rows.find(r => r.key === key);
  const row = selected ?? (data.loading && key ? undefined : rows[0]);
  const single = narrow && detail && !!selected;
  const select = (r: Row, open: boolean) => { setKey(r.key); setDetail(narrow && open); };
  useEffect(() => {
    if (!selected && row) { setKey(row.key); setDetail(false); }
  }, [selected, row?.key]);
  useEffect(() => {
    if (single) root.current?.querySelector<HTMLButtonElement>('[data-testid="sites-back"]')?.focus();
  }, [single]);
  const back = () => {
    setDetail(false);
    requestAnimationFrame(() => root.current?.querySelector<HTMLButtonElement>('[aria-pressed="true"]')?.focus());
  };
  const server = row?.profile && data.servers.get(row.profile.target);
  return <div className="screen sites" ref={root} data-testid="screen-fleet-apps">
    <PageHead icon="layers" parents={single ? [{ label: t("nav.apps"), onOpen: back, testId: "sites-back" }] : []} title={single ? selected.name : t("nav.apps")} note={single ? undefined : String(rows.length)}>
      <div className="head-actions">
        <RefreshButton ref={data.ops.refresh} onClick={data.refresh} testId="sites-refresh" />
        <button type="button" className="btn btn-primary" onClick={props.onStore} data-testid="sites-store"><LineIcon name="plus" />{t("store.open")}</button>
      </div>
    </PageHead>
    <Feedback data={data} onLogin={props.onLogin} />
    <div className="sites-split">
      {!single && <section className="sites-browser">
        {controls}
        {rows.length ? <List cards={props.cards} rows={rows} site={data.site} selected={row} select={select} /> :
          <p className="meta" role="status">{t(data.loading ? "resource.loading" : data.rows.length ? "sites.noMatch" : "sites.empty")}</p>}
        {!data.loading && !rows.length && <button data-testid="sites-servers" className="btn btn-ghost" onClick={props.onServers}>
          <LineIcon name="server" />{t("nav.servers")}</button>}
      </section>}
      {row && (!narrow || single) && <ApplicationDetail key={JSON.stringify([row.key, row.seen, row.locked])}
        revision={`${data.version}:${server?.revisions?.get(row.key) ?? 0}`} {...props} {...data.site} row={row} previews={previewsOf(row, data.rows)} onPreview={r => select(r, true)} result={data.site.checks.get(row.key)} busy={data.ops.busy.has(row.key)}
        links={server?.links.filter(d => d.id === row.name) ?? []} />}
    </div>
  </div>;
}
