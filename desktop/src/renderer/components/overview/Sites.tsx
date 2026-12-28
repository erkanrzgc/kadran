import { useLanguage, useT } from "../../i18n/I18nProvider.tsx";
import { tone, visibleRows, type Row, type SiteResult, type Tone } from "../../lib/applications.ts";
import { formatCount, relativeTime } from "../../lib/format.ts";
import { requestsOf } from "../../lib/overview-detail.ts";
import { certificate } from "../../lib/overview.ts";
import type { TrafficView } from "../../lib/traffic.ts";
import { PlaceTile } from "../../screens/ApplicationDetail.tsx";
import { LineIcon, type LineIconName } from "../LineIcon.tsx";
import { ReleaseState } from "../ReleaseState.tsx";

export const SITE_ROWS = 8;
/** Bu sürenin üstündeki yanıt yavaştır; çubuk da burada dolar. */
const SLOW_MS = 1000;

interface Props {
  rows: readonly Row[];
  checks: ReadonlyMap<string, SiteResult>;
  traffic: ReadonlyMap<string, TrafficView>;
  now: number;
  onApp: (key: string) => void;
}

const STATUS: Record<Tone, string> = { ok: "overview.site_ok", warn: "overview.site_warn", bad: "overview.site_bad", muted: "overview.site_unknown" };

function Head({ icon, label }: { icon: LineIconName; label: string }) {
  return <th scope="col"><span className="ov-th"><LineIcon name={icon} size={14} />{label}</span></th>;
}

/** Bütün siteler tek tabloda, sorunlu olan önce. */
export function Sites({ rows, checks, traffic, now, onApp }: Props) {
  const t = useT();
  const language = useLanguage();
  const shown = visibleRows(rows, checks, "", "").slice(0, SITE_ROWS);
  return (
    <div className="table-wrap">
      <table className="data-table ov-table" data-testid="overview-sites">
        <thead><tr>
          <Head icon="layers" label={t("overview.col_site")} /><Head icon="activity" label={t("overview.col_status")} /><Head icon="clock" label={t("overview.col_answer")} />
          <Head icon="globe" label={t("overview.col_requests")} /><Head icon="deploy" label={t("overview.col_deploy")} /><Head icon="lock" label={t("overview.col_certificate")} />
        </tr></thead>
        <tbody>{shown.map((row) => {
          const result = checks.get(row.key);
          const level = tone(row, result);
          const answered = result && result.state !== "no_answer" ? result.durationMs : null;
          const requests = requestsOf(row, traffic);
          const cert = certificate(result?.certificateExpires, now);
          return (
            <tr key={row.key} data-testid="overview-site" data-name={row.name} data-place={row.place}>
              <td className="cell-fit">
                <button type="button" className="ov-site" onClick={() => onApp(row.key)} data-testid="overview-site-open">
                  <PlaceTile row={row} size="sm" /><span><strong>{row.name}</strong><span>{row.domain || row.label}</span></span>
                </button>
              </td>
              <td><span className={`ov-badge is-${level}`}><i className={`dot is-${level}`} aria-hidden="true" />{t(row.locked && !result ? "overview.site_locked" : STATUS[level])}</span></td>
              <td>{answered === null ? <span className="cell-faint">—</span> : (
                <span className={answered >= SLOW_MS ? "ov-answer is-warn" : "ov-answer"}><span className="mono">{`${formatCount(answered, language)} ms`}</span>
                  <span className="meter-track" aria-hidden="true"><i className="meter-fill" style={{ transform: `scaleX(${Math.min(1, answered / SLOW_MS)})` }} /></span></span>)}</td>
              <td className="mono">{requests === null ? <span className="cell-faint">—</span> : t("overview.per_minute", { count: formatCount(requests, language) })}</td>
              <td>{row.last ? <span className="ov-last"><ReleaseState state={row.last.state} />{row.last.time ? <span className="cell-faint">{relativeTime(row.last.time, now, language)}</span> : null}</span> : <span className="cell-faint">—</span>}</td>
              <td>{cert ? <span className={`ov-line-note is-${cert.tone}`}>{t(cert.days < 0 ? "domains.expired" : "domains.days_left", { count: Math.max(0, cert.days) })}</span> : <span className="cell-faint">—</span>}</td>
            </tr>
          );
        })}</tbody>
      </table>
    </div>
  );
}
