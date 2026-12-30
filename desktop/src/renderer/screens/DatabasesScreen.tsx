import { useMemo, useState } from "react";
import { bridge, type Profile } from "../bridge.ts";
import { DatabaseCard, DatabaseDialog, StoredDatabaseCard } from "../components/DatabaseCard.tsx";
import { FleetResults } from "../components/FleetResults.tsx";
import { ReadyServices } from "../components/ReadyServices.tsx";
import { RefreshButton } from "../components/RefreshButton.tsx";
import { useInventory } from "../hooks/useInventory.ts";
import { useManagementQuery } from "../hooks/useManagementQuery.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import { databaseReader, engines, type AppRow, type Prepare } from "../lib/databases.ts";
import { errorText } from "../lib/errors.ts";
import { classifyFailure, type FleetCard, type UnreadServer } from "../lib/fleet.ts";
import { LineIcon } from "../components/LineIcon.tsx";
import { PageHead } from "../components/PageHead.tsx";

interface Props {
  profiles: readonly Profile[];
  cards: readonly FleetCard[];
  revision: number;
  prepare: Prepare;
  onLogin: (name: string) => void;
  onServers: () => void;
  onApps: () => void;
}

const pageReader = databaseReader(bridge.databasesList);

async function readFleet(profiles: Profile[], read: ReturnType<typeof pageReader>) {
  const results = await Promise.allSettled(profiles.map(({ target }) => read(target)));
  const unread: UnreadServer[] = [];
  const apps: AppRow[] = [];
  results.forEach((result, i) => {
    const { target, name } = profiles[i]!;
    if (result.status === "rejected") unread.push({ target, name, reason: classifyFailure(errorText(result.reason)) });
    else for (const app of result.value.apps) apps.push({ ...app, target, server: name });
  });
  return { apps, unread };
}

function useDatabases({ profiles, revision }: Props) {
  const key = JSON.stringify(profiles.map(({ target, name }) => ({ target, name })));
  const load = useMemo(() => {
    const read = pageReader();
    return () => readFleet(JSON.parse(key), read);
  }, [key, revision]);
  const query = useManagementQuery(load);
  const apps = query.data?.apps ?? [];
  const entries = apps.flatMap((app) => engines.map((engine) => ({ app, engine, state: app[engine].state })));
  const cards = entries.filter(({ state }) => !["absent", "failed", "unsupported"].includes(state));
  const failed = entries.filter(({ state }) => state === "failed");
  const unsupported = new Map(entries.filter(({ state }) => state === "unsupported").map((row) => [row.app.target + ":" + row.engine, row]));
  const available = apps.filter((app) => engines.some((engine) => app[engine].state === "absent"));
  return { ...query, apps, cards, failed, unsupported, available };
}

export function DatabasesScreen(props: Props) {
  const t = useT();
  const [adding, setAdding] = useState(false);
  const { data, apps, loading, reload, cards, failed, unsupported, available } = useDatabases(props);
  const { servers: known } = useInventory();
  // Şu an okunamayan sunucudan son bilinenler; neden okunamadığı listenin üstünde yazar.
  const stored = (data?.unread ?? []).flatMap((server) => {
    const saved = known.get(server.target)?.saved.databases;
    return saved ? saved.rows.map((database) => ({ server, database, seen: saved.seen })) : [];
  });
  const attention = cards.filter(({ state }) => state !== "running").length;
  const servers = new Set([...cards.map(({ app }) => app.target), ...stored.map(({ server }) => server.target)]).size;
  const issues = failed.length + unsupported.size;
  const total = cards.length + stored.length;
  const summary = total === 0 ? undefined : [t("db.count", { count: total }), t("db.servers", { count: servers }), attention > 0 ? t("db.attention", { count: attention }) : ""].filter(Boolean).join(" ");
  const empty = !apps.length && props.profiles.length ? "db.no_apps" : "db.empty";
  return (
    <div className="screen">
      <PageHead icon="database" title={t("nav.databases")} note={summary} summary>
        <div className="head-actions">
          <RefreshButton disabled={loading} onClick={() => { setAdding(false); void reload(); }} testId="db-refresh" />
          <button className="btn btn-primary" data-testid="db-new" disabled={!available.length} onClick={() => setAdding(true)}><LineIcon name="plus" />{t("db.new")}</button>
        </div>
      </PageHead>
      {failed.map(({ app, engine }) => <p className="fleet-note" key={app.target + ":" + app.id + engine}>{t("db.failed", { server: app.server, app: app.id, engine: t(`db.${engine}`) })}</p>)}
      {[...unsupported].map(([key, { app, engine }]) => <p className="fleet-note" key={key}>{t("db.old", { server: app.server, engine: t(`db.${engine}`), version: engine === "db" ? "v0.17.0" : "v0.18.0" })}</p>)}
      <FleetResults id="databases" icon="database" empty={empty} rows={cards.length + stored.length + issues} loading={loading} unread={data?.unread ?? []} onLogin={props.onLogin} onServers={props.onServers}>
        <div className="izgara db-grid">
          {cards.map(({ app, engine }) => <DatabaseCard key={app.target + ":" + app.id + ":" + engine} app={app} engine={engine} prepare={props.prepare} />)}
          {stored.map(({ server, database, seen }) => <StoredDatabaseCard key={server.target + ":" + database.id + ":" + database.engine} database={database} server={server.name} target={server.target} seen={seen} onLogin={server.reason === "totp" ? () => props.onLogin(server.name) : undefined} />)}
        </div>
      </FleetResults>
      {data && !apps.length && !data.unread.length && props.profiles.length > 0 && <div><button className="btn btn-ghost" onClick={props.onApps} data-testid="db-apps"><LineIcon name="layers" />{t("db.apps")}</button></div>}
      <p className="meta">{t("db.hint")}</p>
      <ReadyServices cards={props.cards} prepare={props.prepare} />
      {adding && available.length > 0 && <DatabaseDialog apps={available} prepare={props.prepare} close={() => setAdding(false)} />}
    </div>
  );
}
