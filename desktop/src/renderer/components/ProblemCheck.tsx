import { useEffect, useRef, useState } from "react";

import { bridge, type Profile } from "../bridge.ts";
import { useInventory } from "../hooks/useInventory.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import { bugReport } from "../lib/bug-report.ts";
import { errorText } from "../lib/errors.ts";
import type { FixId } from "../lib/fixes.ts";
import { checkLines, type CheckLine, type Findings } from "../lib/problem-check.ts";
import type { VersionPayload } from "../lib/types.ts";
import { LineIcon } from "./LineIcon.tsx";
import { Panel } from "./Panel.tsx";

const read = async <T,>(work: Promise<T>): Promise<T | null> => work.catch(() => null);

/** Sunucuya ve istenirse uygulamanın sitesine sorar; hiçbir şeyi değiştirmez. */
async function investigate(target: string, name: string): Promise<Findings> {
  const start = performance.now();
  try {
    const status = await bridge.status(target);
    const ms = Math.round(performance.now() - start);
    const [alarms, overview] = await Promise.all([read(bridge.alarmsList(target)), name ? read(bridge.appsOverview(target)) : null]);
    if (!name) return { status, failure: null, ms, alarms };
    const app = overview?.apps.find((a) => a.name === name) ?? null;
    return { status, failure: null, ms, alarms, app, site: app?.domain ? await read(bridge.checkSite(target, name, app.domain)) : null };
  } catch (err) {
    return { status: null, failure: errorText(err), ms: 0, alarms: null, ...(name ? { app: null } : {}) };
  }
}

const ICONS = { ok: "check", warn: "alert", bad: "alert", unknown: "info" } as const;

function Line({ line, onFix }: { line: CheckLine; onFix: (id: FixId) => void }) {
  const t = useT();
  const { id, level, text, value, fix } = line;
  return (
    <div className="check-line" data-testid={`check-${id}`} data-level={level}>
      <LineIcon name={ICONS[level]} />
      <div className="set-label"><strong>{t(`check.${id}`)}</strong><span>{t(`check.said.${text}`, { value: value ?? "" })}</span></div>
      {fix ? <button type="button" className="btn btn-ghost" onClick={() => onFix(fix)} data-testid={`check-fix-${id}`}><LineIcon name="help" />{t("check.fix")}</button> : <span className={`check-level is-${level === "unknown" ? "muted" : level}`}>{t(`check.level.${level}`)}</span>}
    </div>
  );
}

function Report({ text }: { text: string }) {
  const t = useT();
  const [label, setLabel] = useState("report.copy");
  const copy = () => bridge.copyText(text).then(() => setLabel("vc.copied"), () => setLabel("vc.copyError"));
  return (
    <div className="report" data-testid="report">
      <p className="hint">{t("report.hint")}</p>
      <pre className="report-text" tabIndex={0} data-testid="report-text">{text}</pre>
      <button type="button" className="btn btn-ghost" onClick={() => void copy()} data-testid="report-copy"><LineIcon name="copy" />{t(label)}</button>
    </div>
  );
}

/** Sunucu ve uygulama seçilir, sık sorunlar tek tek denetlenir; sonuçtan şifresiz bir hata özeti çıkar (K-224). */
export function ProblemCheck({ profiles, version, onFix }: { profiles: readonly Profile[]; version: VersionPayload | null; onFix: (id: FixId) => void }) {
  const t = useT();
  const { rows } = useInventory();
  const [chosen, setTarget] = useState("");
  const [app, setApp] = useState("");
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<{ found: Findings; lines: CheckLine[]; report: string } | null>(null);
  const [showReport, setShowReport] = useState(false);
  const turn = useRef(0);
  useEffect(() => () => { turn.current += 1; }, []);
  const profile = profiles.find((p) => p.target === chosen) ?? profiles[0];
  const names = rows.filter((row) => row.profile?.target === profile?.target).map((row) => row.name);
  const pick = (apply: () => void) => { turn.current += 1; apply(); setResult(null); setShowReport(false); setBusy(false); };
  if (!profile) return null;
  const run = async () => {
    const mine = (turn.current += 1);
    setBusy(true);
    setShowReport(false);
    const found = await investigate(profile.target, app);
    if (mine !== turn.current) return;
    const lines = checkLines(found, Date.now());
    const known = [profile.name, profile.target, found.status?.hostname ?? "", ...rows.flatMap((row) => [row.name, row.domain])];
    setResult({ found, lines, report: bugReport({ version, found, lines, known }) });
    setBusy(false);
  };
  return (
    <Panel icon="search" title={t("check.title")} testId="problem-check" state={busy ? "running" : result ? "done" : "idle"}>
      <p className="hint">{t("check.hint")}</p>
      <div className="check-pick">
        <select className="sel" value={profile.target} aria-label={t("fleet.col_server")} onChange={(event) => pick(() => { setTarget(event.target.value); setApp(""); })} data-testid="check-server">
          {profiles.map((p) => <option key={p.target} value={p.target}>{p.name}</option>)}
        </select>
        <select className="sel" value={app} aria-label={t("check.app")} onChange={(event) => pick(() => setApp(event.target.value))} data-testid="check-app">
          <option value="">{t("check.no_app")}</option>
          {names.map((name) => <option key={name} value={name}>{name}</option>)}
        </select>
        <button type="button" className="btn btn-primary" disabled={busy} onClick={() => void run()} data-testid="check-run"><LineIcon name="play" />{t(busy ? "check.running" : "check.run")}</button>
      </div>
      {result ? (
        <div role="status">
          {result.lines.map((line) => <Line key={line.id} line={line} onFix={onFix} />)}
          {showReport ? <Report text={result.report} /> : <button type="button" className="btn btn-ghost" onClick={() => setShowReport(true)} data-testid="report-show"><LineIcon name="bug" />{t("report.show")}</button>}
        </div>
      ) : null}
    </Panel>
  );
}
