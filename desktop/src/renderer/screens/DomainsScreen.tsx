import { useState } from "react";

import { bridge } from "../bridge.ts";
import { LineIcon } from "../components/LineIcon.tsx";
import { RefreshButton } from "../components/RefreshButton.tsx";
import { PageHead } from "../components/PageHead.tsx";
import { useInventory } from "../hooks/useInventory.ts";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { tone, type Row, type SiteResult, type Tone } from "../lib/applications.ts";
import { formatTime } from "../lib/format.ts";
import { certificate } from "../lib/overview.ts";
import { PLATFORMS } from "../lib/providers.ts";
import { useToast } from "../toast/ToastProvider.tsx";
import { PlaceTile } from "./ApplicationDetail.tsx";
import { Th } from "../components/Th.tsx";

const openSite = (row: Row) => (row.platform === "vercel" ? bridge.openVercel(row.name) : row.platform === "railway" ? bridge.openRailway(row.service!) : bridge.openApp(row.profile!.target, row.name, row.domain));

/** Yalnız sitenin yanıtı: başarısız dağıtım bu sayfanın konusu değil. Platformun sitesi buradan ölçülmez. */
function siteLevel(row: Row, result: SiteResult | undefined): Tone {
  if (!result) return row.platform ? tone(row) : "muted";
  return result.state === "open" ? "ok" : result.state === "responds" ? "warn" : "bad";
}

interface CellProps { row: Row; result: SiteResult | undefined; ready: boolean }

/** Sonucu olmayan sitede: ölçüm sürüyor mu, yoksa hiç ölçülemiyor mu? */
const pending = ({ row, ready }: CellProps) => (row.checkable && !ready ? "sites.checking" : "domains.unknown");

function CertificateCell({ now, ...cell }: CellProps & { now: number }) {
  const { row, result } = cell;
  const t = useT();
  const language = useLanguage();
  if (row.platform) return <span className="cell-faint">{t("domains.managed", { platform: PLATFORMS[row.platform].name })}</span>;
  const cert = certificate(result?.certificateExpires, now);
  if (!cert) return <span className="cell-faint">{t(result ? "domains.unknown" : pending(cell))}</span>;
  return (
    <span className="cert" data-level={cert.tone} title={formatTime(result!.certificateExpires!, language)}>
      <i className={`dot is-${cert.tone}`} aria-hidden="true" />{t(cert.days < 0 ? "domains.expired" : "domains.days_left", { count: Math.max(0, cert.days) })}
    </span>
  );
}

function DnsCell(cell: CellProps) {
  const { row, result } = cell;
  const t = useT();
  if (row.platform) return <span className="cell-faint">{t("domains.managed", { platform: PLATFORMS[row.platform].name })}</span>;
  if (!result) return <span className="cell-faint">{t(pending(cell))}</span>;
  if (!result.points) return <span className="cell-faint">{t("domains.unknown")}</span>;
  const dot = result.points === "server" ? "ok" : result.points === "missing" ? "bad" : "muted";
  return <span className="cert" data-level={dot} title={result.points === "elsewhere" ? t("domains.elsewhere_hint") : undefined}><i className={`dot is-${dot}`} aria-hidden="true" />{t(`domains.${result.points}`, { name: row.label })}</span>;
}

/** Alan adları: site yanıt veriyor mu, sertifika ne zaman bitiyor, DNS doğru yere mi bakıyor. */
export function DomainsScreen({ onApp }: { onApp: (key: string) => void }) {
  const t = useT();
  const toast = useToast();
  const { rows, site, refresh, loading } = useInventory();
  const [search, setSearch] = useState("");
  const query = search.trim().toLowerCase();
  const named = rows.filter((row) => row.domain).sort((a, b) => a.domain.localeCompare(b.domain));
  const shown = named.filter((row) => [row.domain, row.name, row.label].some((v) => v.toLowerCase().includes(query)));
  const bare = rows.filter((row) => !row.domain && row.state !== "failed");
  return (
    <div className="screen" data-testid="screen-domains">
      <PageHead icon="globe" title={t("nav.domains")} note={t("domains.subtitle")}>
        <div className="head-actions">
          <RefreshButton onClick={refresh} testId="domains-refresh" />
        </div>
      </PageHead>
      {site.offline ? <p className="fleet-note" role="status">{t("sites.offline")}</p> : null}
      <label className="list-search"><LineIcon name="search" size={15} />
        <input type="search" className="field" placeholder={t("domains.search")} aria-label={t("domains.search")} value={search} onChange={(e) => setSearch(e.target.value)} data-testid="domains-search" /></label>
      {shown.length === 0 ? <p className="meta" role="status" data-testid="domains-empty">{t(loading ? "resource.loading" : named.length > 0 ? "sites.noMatch" : "domains.empty")}</p> : (
        <div className="well is-flush"><div className="table-wrap"><table className="data-table stack-table domain-table" data-testid="domains-table">
          <thead><tr><Th icon="globe" label={t("domains.col_domain")} /><Th icon="activity" label={t("domains.col_site")} /><Th icon="lock" label={t("domains.col_certificate")} /><Th icon="branch" label={t("domains.col_dns")} /><th scope="col"><span className="visually-hidden">{t("sites.openSite")}</span></th></tr></thead>
          <tbody>{shown.map((row) => {
            const result = site.checks.get(row.key);
            const level = siteLevel(row, result);
            return (
              <tr key={row.key} data-testid="domain-row" data-domain={row.domain}>
                <td><button type="button" className="domain-cell" onClick={() => onApp(row.key)} data-testid="domain-app"><PlaceTile row={row} size="sm" /><span><strong>{row.domain}</strong><span>{row.name} · {row.label}</span></span></button></td>
                <td><span className="cert" data-level={level}><i className={`dot is-${level}`} aria-hidden="true" />{t(result ? `sites.${result.state}` : `sites.${level}`, { code: result?.code ?? "" })}{result && result.state !== "no_answer" ? <span className="cell-faint">{t("topbar.rtt", { ms: result.durationMs })}</span> : null}</span></td>
                <td><CertificateCell row={row} result={result} ready={site.ready} now={site.now} /></td>
                <td><DnsCell row={row} result={result} ready={site.ready} /></td>
                <td><button type="button" className="icon-btn" disabled={!row.platform && !row.checkable} title={t("sites.openSite")} aria-label={t("domains.open", { domain: row.domain })} onClick={() => void openSite(row).catch(() => toast("vc.openError"))} data-testid="domain-open"><LineIcon name="external" /></button></td>
              </tr>
            );
          })}</tbody>
        </table></div></div>
      )}
      {bare.length > 0 && !query ? <p className="meta" data-testid="domains-bare">{t("domains.bare", { names: bare.map((row) => `${row.name} (${row.label})`).join(", ") })}</p> : null}
      <p className="meta">{t("domains.hint")}</p>
    </div>
  );
}
