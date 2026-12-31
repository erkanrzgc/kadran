import { useState } from "react";

import { bridge } from "../../bridge.ts";
import { useInventory } from "../../hooks/useInventory.ts";
import { useStoreUpdates } from "../../hooks/useStoreUpdates.ts";
import { useT } from "../../i18n/I18nProvider.tsx";
import { errorText } from "../../lib/errors.ts";
import { updateAvailable, type FleetCard } from "../../lib/fleet.ts";
import { versionLabel } from "../../lib/format.ts";
import { providerView } from "../../lib/providers.ts";
import type { VersionPayload } from "../../lib/types.ts";
import { checkOutcome, upgradeCommand } from "../../lib/updates.ts";
import { useToast } from "../../toast/ToastProvider.tsx";
import { BrandTile } from "../BrandTile.tsx";
import { CommandLine } from "../CommandLine.tsx";
import { LineIcon } from "../LineIcon.tsx";
import { Panel } from "../Panel.tsx";

type Prepare = (server: string, line: string) => void;
type Check = { latest: string } | { error: string } | "running" | null;

/** Bu bilgisayardaki Kadran. Denetim yalnız düğmeyle; Kadran bir şey indirip kurmaz. */
function AppUpdate({ version }: { version: VersionPayload | null }) {
  const t = useT();
  const toast = useToast();
  const [check, setCheck] = useState<Check>(null);
  const run = () => {
    setCheck("running");
    bridge.latestRelease().then((latest) => setCheck({ latest }), (err: unknown) => setCheck({ error: errorText(err) }));
  };
  const done = check !== null && check !== "running" ? check : null;
  const outcome = done && "latest" in done && version ? checkOutcome(version.version, done.latest) : null;
  return (
    <div>
      <p className="hint">{t("updates.app_hint")}</p>
      <div className="set-line">
        <div className="set-label">
          <strong className="mono" data-testid="about">{t("about.line", { version: version ? versionLabel(version.version) : "…", protocol: version ? version.protocol : "…" })}</strong>
          <span role="status" data-testid="update-state">
            {check === "running" ? t("updates.checking") : done && "error" in done ? done.error : outcome && done && "latest" in done ? t(`updates.${outcome}`, { version: done.latest }) : null}
          </span>
        </div>
        {outcome && outcome !== "current" ? <button type="button" className="btn btn-primary" onClick={() => void bridge.openRelease().catch((err: unknown) => toast("toast.github_open_failed", { error: errorText(err) }))} data-testid="update-open"><LineIcon name="external" />{t("updates.open")}</button> : null}
        <button type="button" className="btn btn-ghost" disabled={check === "running" || !version} onClick={run} data-testid="update-check"><LineIcon name="refresh" />{t("updates.check")}</button>
      </div>
    </div>
  );
}

function ServerVersion({ card, client }: { card: FleetCard; client: string | null }) {
  const t = useT();
  const { name, target, provider } = card.profile;
  const view = providerView(provider ?? "");
  const server = card.status?.daemon_version || null;
  const old = server !== null && client !== null && updateAvailable(server, client);
  const state = server === null ? t(card.state === "totp" ? "fleet.totp_required" : card.state === "loading" ? "resource.loading" : "fleet.unreachable") : t(old ? "updates.server_old" : "updates.server_current", { version: versionLabel(server), client: versionLabel(client ?? "") });
  return (
    <div className="set-line" data-testid={`update-server-${target}`}>
      <BrandTile icon={view.icon} color={view.color} ink={view.ink} size="sm" />
      <div className="set-label"><strong>{name}</strong><span>{state}</span>{old ? <CommandLine command={upgradeCommand(card.profile)} /> : null}{old && !card.profile.hasAdmin ? <span>{t("updates.no_admin")}</span> : null}</div>
    </div>
  );
}

/** Mağazadan kurulan ve bu sürümde yenisi olan uygulamalar. Yükseltme konsolda hazırlanır. */
function StoreApps({ prepare }: { prepare: Prepare }) {
  const t = useT();
  const { installed, updates, unread, loading } = useStoreUpdates(useInventory().rows);
  const state = installed === 0 ? "none" : loading ? "loading" : updates.length > 0 ? "new" : unread > 0 ? "unread" : "current";
  return (
    <Panel icon="layers" title={t("updates.store")} testId="update-store" state={state}>
      <p className="hint">{t("updates.store_hint")}</p>
      {updates.map((row) => (
        <div className="set-line" key={row.key} data-testid={`update-app-${row.name}`}>
          <LineIcon name="box" />
          <div className="set-label"><strong>{row.name}</strong><span>{t("updates.store_new", { server: row.label })}</span></div>
          <button type="button" className="btn btn-ghost" onClick={() => prepare(row.label, `app upgrade ${row.name}`)} data-testid={`update-app-go-${row.name}`}><LineIcon name="deploy" />{t("store.update_action")}</button>
        </div>
      ))}
      {state === "none" ? <span className="empty">{t("updates.store_none")}</span> : null}
      {state === "loading" ? <span className="empty">{t("resource.loading")}</span> : null}
      {state === "current" ? <p className="meta">{t("updates.store_current", { count: installed })}</p> : null}
      {unread > 0 ? <p className="meta is-warn">{t("updates.store_unread", { count: unread })}</p> : null}
    </Panel>
  );
}

/** Güncellemeler: bu bilgisayar, sunucular ve mağaza uygulamaları. */
export function UpdateSettings({ version, cards, prepare }: { version: VersionPayload | null; cards: readonly FleetCard[]; prepare: Prepare }) {
  const t = useT();
  return (
    <>
      <Panel icon="refresh" title={t("updates.app")}><AppUpdate version={version} /></Panel>
      <Panel icon="server" title={t("updates.servers")}>
          <p className="hint">{t("updates.servers_hint")}</p>
          {cards.length === 0 ? <span className="empty">{t("settings.no_servers")}</span> : cards.map((card) => <ServerVersion key={card.profile.target} card={card} client={version?.version ?? null} />)}
      </Panel>
      <StoreApps prepare={prepare} />
    </>
  );
}
