import { useCallback, useEffect, useRef, useState } from "react";

import type { FleetCard } from "../lib/fleet.ts";
import { AuditTable } from "../components/AuditTable.tsx";
import { ChainCard } from "../components/ChainCard.tsx";
import { HeadActions } from "../components/HeadActions.tsx";
import { KeyValues } from "../components/KeyValues.tsx";
import type { Profile } from "../bridge.ts";
import { Panel } from "../components/Panel.tsx";
import { RefreshButton } from "../components/RefreshButton.tsx";
import { ResourceHistory } from "../components/ResourceHistory.tsx";
import { ResourcePanel } from "../components/ResourcePanel.tsx";
import type { ServerView } from "../components/ServerPage.tsx";
import { ServerRemoval } from "../components/ServerRemoval.tsx";
import { ServerSide } from "../components/ServerSide.tsx";
import { SignInCard } from "../components/SignInCard.tsx";
import { Sparkline } from "../components/Sparkline.tsx";
import { Tile } from "../components/Tile.tsx";
import { useAudit } from "../hooks/useAudit.ts";
import type { ServerApi } from "../hooks/useServer.ts";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { auditPlaceholderKey } from "../lib/audit-view.ts";
import { chainView, worstTone } from "../lib/chain.ts";
import { diskUsedPercent } from "../lib/fleet.ts";
import { formatTime, humanBytes, humanDuration } from "../lib/format.ts";
import { providerView } from "../lib/providers.ts";
import { statusMetaKeys } from "../lib/health.ts";
import { LineIcon } from "../components/LineIcon.tsx";

/** Coolify'daki gibi: açıkken her 10 saniyede yenile. Varsayılan kapalı. */
const LIVE_INTERVAL_MS = 10_000;
const PREVIEW_SIZE = 10;

interface Props {
  server: ServerApi;
  profile: Profile | null;
  /** Filodaki kaydı; yan sütun buradan. Kaydı olmayan sunucuda yok. */
  card: FleetCard | null;
  revision: number;
  onEdit: (target: string) => void;
  onNavigate: (view: ServerView) => void;
}

export function StatusScreen({ server, profile, card, revision, onEdit, onNavigate }: Props) {
  const t = useT();
  const language = useLanguage();
  const { target, status, verify, rtt, rttSamples, stale, verifiedAt, verifyStale } = server.state;
  const [live, setLive] = useState(false);
  const audit = useAudit(target, PREVIEW_SIZE);
  const { refresh } = server;
  const { loadNewest } = audit;
  // Tur belirteci: hedef değişince sıfırlanır, eski turun finally'si yenisini silmez.
  const busy = useRef<object | null>(null);
  const [refreshing, setRefreshing] = useState(false);

  // Durum ve son kayıtlar birlikte yenilenir; durum başarısızsa tek bildirim
  // yeter, kayıtlar istenmez. Önceki tur bitmediyse yenisi başlamaz.
  const reload = useCallback(async () => {
    if (busy.current) return;
    const round = {};
    busy.current = round;
    setRefreshing(true);
    try {
      if (await refresh()) await loadNewest();
    } finally {
      if (busy.current === round) {
        busy.current = null;
        setRefreshing(false);
      }
    }
  }, [refresh, loadNewest]);

  // Hedef değişince önceki sunucunun yavaş turu yeni sunucunun yenilemesini engellemesin.
  useEffect(() => {
    busy.current = null;
    setRefreshing(false);
  }, [target]);

  // Aralık; kapatınca, hedef değişince ve ekran kapanınca temizlenir.
  useEffect(() => {
    if (!live || !target) return;
    const id = setInterval(() => void reload(), LIVE_INTERVAL_MS);
    return () => clearInterval(id);
  }, [live, target, reload]);

  if (!target || !status) return null;

  const host = status.host;
  const reachable = status.executor_reachable;
  const root = status.running_as_user === "root";
  const daemonStatus = verifyStale && verify?.daemon_status === "CHAIN_STATUS_VALID" ? undefined : verify?.daemon_status;
  const execStatus = verifyStale && verify?.executor_status === "CHAIN_STATUS_VALID" ? undefined : verify?.executor_status;
  const daemonChain = chainView(daemonStatus);
  const execChain = chainView(execStatus);
  const disk = diskUsedPercent(host);
  const previewKey = auditPlaceholderKey({
    total: audit.records.length,
    shown: audit.records.length,
    failed: audit.failed,
    loaded: audit.loaded,
  });

  return (
    <div className="screen" data-testid="screen-status">
      <HeadActions>
        {rtt !== null ? (
          <span className="chip mono" title={t("topbar.rtt_title")} data-testid="rtt">{t("topbar.rtt", { ms: rtt })}</span>
        ) : null}
        <button type="button" className="btn btn-ghost" disabled={server.state.verifying} onClick={() => void server.verifyChains()} data-testid="verify">
          <LineIcon name="shield" />
          {server.state.verifying ? t("topbar.verifying") : t("topbar.verify")}
        </button>
      </HeadActions>
      {stale || !reachable ? (
        <div className="page-notice is-warn" role="status" data-testid="status-notice">
          <LineIcon name="alert" />
          <p>{stale ? <strong>{t("status.eyebrow_stale")}</strong> : null}{statusMetaKeys(stale, reachable).map((key) => <span key={key}>{t(key)}</span>)}</p>
        </div>
      ) : null}
      <div className={card ? "split" : "split is-single"}>
      <div className="split-main">
      <ResourcePanel target={target} />
      <ResourceHistory target={target} revision={revision} />

      <Panel icon="activity" title={t("status.overview")} actions={<>
            <label className="live">
              <input type="checkbox" checked={live} onChange={(e) => setLive(e.target.checked)} data-testid="live" />
              <i className={live ? "live-dot is-on" : "live-dot"} aria-hidden="true" />
              {t("status.live")}
            </label>
            <RefreshButton disabled={refreshing} onClick={() => void reload()} testId="refresh" />
          </>}>
          <div className="tiles">
            <Tile label={t("tile.uptime")} value={humanDuration(status.daemon_uptime_seconds)} />
            <Tile label={t("tile.rtt")} value={rtt === null ? "—" : t("topbar.rtt", { ms: rtt })}>
              <Sparkline samples={rttSamples} label={t("tile.rtt")} />
            </Tile>
            <Tile
              label={t("tile.executor")}
              value={reachable ? t("value.reachable") : t("value.unreachable")}
              tone={reachable ? "ok" : "warn"}
            />
            <Tile
              label={t("tile.chains")}
              value={`${daemonChain.label} · ${execChain.label}`}
              tone={worstTone(daemonChain.tone, execChain.tone)}
              testId="tile-chains"
            />
          </div>
      </Panel>

      <Panel icon="link" title={t("chains.title")} note={<span data-testid="verification-time" role="status">{verifiedAt ? t("chains.verified_at", { time: formatTime(new Date(verifiedAt).toISOString(), language) }) : t("chains.never_verified")}{verifyStale ? ` ${t("chains.stale")}` : ""}</span>}>
          <div className="chains">
            <ChainCard
              name={t("chains.daemon")}
              status={daemonStatus}
              checked={verify?.records_checked}
              detail={verify?.detail}
              testId="chain-daemon"
            />
            <ChainCard
              name={t("chains.executor")}
              status={execStatus}
              checked={verify?.executor_records_checked}
              detail={verify?.executor_detail}
              testId="chain-executor"
            />
          </div>
          <p className="chain-note">{t("chains.note")}</p>
      </Panel>

      <Panel icon="server" title={t("status.summary")}>
          <KeyValues
            testId="server-summary"
            rows={[
              { label: t("row.os"), value: host?.os || "—" },
              { label: t("row.architecture"), value: host?.architecture || "—", mono: true },
              { label: t("row.kernel"), value: host?.kernel_version || "—", mono: true },
              { label: t("row.kadran"), value: status.daemon_version || "—", mono: true },
              { label: t("row.executor"), value: status.executor_version || "—", mono: true },
              { label: t("row.docker"), value: host?.docker_version || t("value.none"), mono: true },
              { label: t("row.name"), value: status.hostname || "—", mono: true },
              { label: t("row.disk"), value: disk === null ? "—" : `${disk}% · ${humanBytes(host!.disk_total_bytes)}`, mono: true },
              root
                ? { label: t("row.user"), value: t("value.broken_install", { user: "root" }), tone: "bad" }
                : { label: t("row.user"), value: status.running_as_user || "—", mono: true },
            ]}
          />
      </Panel>

      <Panel icon="link" title={t("status.connection")} actions={<button type="button" className="btn btn-ghost" disabled={!profile} onClick={() => onEdit(target)} data-testid="server-edit"><LineIcon name="edit" />{t("fleet.edit")}</button>}>
          <KeyValues
            testId="server-connection"
            rows={[
              { label: t("fleet.name"), value: profile?.name ?? target },
              { label: t("fleet.provider"), value: profile?.provider ? providerView(profile.provider).name : t("fleet.no_provider") },
              { label: t("rail.target_label"), value: target, mono: true },
            ]}
          />
      </Panel>

      <SignInCard target={target} revision={revision} />

      <Panel icon="shield" title={t("audit.recent")} flush actions={<button type="button" className="ov-more" onClick={() => onNavigate("audit")} data-testid="see-all">{t("audit.see_all")}<LineIcon name="next" size={12} /></button>}>
          <AuditTable
            records={audit.records}
            testId="audit-preview"
            placeholder={previewKey ? t(previewKey) : undefined}
          />
      </Panel>

      {profile ? <ServerRemoval /> : null}
      </div>
      {card ? <ServerSide card={card} /> : null}
      </div>
    </div>
  );
}
