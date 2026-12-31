import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";

import { isCancelled } from "../../shared/management.ts";
import { bridge, type AgentCommand, type AgentEntry, type AgentPermissions, type AgentState, type Profile } from "../bridge.ts";
import { CommandLine } from "../components/CommandLine.tsx";
import { LineIcon } from "../components/LineIcon.tsx";
import { PageHead } from "../components/PageHead.tsx";
import { Panel } from "../components/Panel.tsx";
import { Segmented } from "../components/Segmented.tsx";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { agentName, choices, commandState, connections, isKnownTool, needsApp, OUTCOMES, SWITCHES, toggled, withApp, type Agent } from "../lib/agents.ts";
import type { Row } from "../lib/applications.ts";
import { errorText } from "../lib/errors.ts";
import { formatTime, relativeTime } from "../lib/format.ts";

interface Props {
  profiles: readonly Profile[];
  rows: readonly Row[];
}

/** Yardımcının yeni işleri bu aralıkla okunur; yalnız bu bilgisayardaki dosya. */
const POLL_MS = 3000;
const SHORT_LIST = 6;
/** Bundan çok sunucu yan yana sığmaz, listeye döner. */
const SIDE_BY_SIDE = 3;

function useAgents(target: string) {
  const [state, setState] = useState<AgentState | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  /** Kayıttan önce başlamış okuma, kaydın sonucunun üstüne yazmasın. */
  const turn = useRef(0);
  const read = useCallback(async () => {
    const mine = turn.current;
    try {
      const next = await bridge.agentState(target);
      if (mine === turn.current) setState(next);
    } catch (err) {
      if (mine === turn.current) setError(errorText(err));
    }
  }, [target]);
  useEffect(() => {
    turn.current += 1;
    setState(null);
    setError(null);
    void read();
    const timer = setInterval(() => { if (!document.hidden) void read(); }, POLL_MS);
    return () => { turn.current += 1; clearInterval(timer); };
  }, [read]);
  const save = async (next: AgentPermissions) => {
    const mine = (turn.current += 1);
    setSaving(true);
    setError(null);
    try {
      const saved = await bridge.agentPermissions(target, next);
      if (mine === turn.current && !isCancelled(saved)) setState(saved);
    } catch (err) {
      if (mine === turn.current) setError(errorText(err));
    }
    setSaving(false);
  };
  return { state, error, saving, save };
}

function Connect() {
  const t = useT();
  const [agent, setAgent] = useState<Agent>("claude");
  const [command, setCommand] = useState<AgentCommand | null>(null);
  useEffect(() => {
    let alive = true;
    bridge.agentCommand().then((found) => { if (alive) setCommand(found); }, () => {});
    return () => { alive = false; };
  }, []);
  const ready = command ? commandState(command) : null;
  return (
    <Panel icon="link" title={t("agents.connect")} testId="agents-connect" actions={
      <Segmented label={t("agents.which")} value={agent} onChange={setAgent} options={[
        { value: "claude", label: "Claude", testId: "agents-claude" },
        { value: "chatgpt", label: "ChatGPT", testId: "agents-chatgpt" },
        { value: "gemini", label: "Gemini", testId: "agents-gemini" },
        { value: "open", label: t("agents.open"), testId: "agents-open" },
        { value: "other", label: t("agents.other"), testId: "agents-other" },
      ]} />
    }>
      {connections(agent).map(({ app, text, kind }) => (
        <div className="agents-connection" key={agent + app} data-testid="agents-connection">
          <p className="agents-text">{t(kind === "run" ? "agents.run_once" : kind === "start" ? "agents.start_ollama" : app ? "agents.add_config" : "agents.add_config_any", { app })}</p>
          <CommandLine command={text} />
        </div>
      ))}
      {agent === "claude" || agent === "other" ? null : <p className="agents-never"><LineIcon name="info" /><span>{t(`agents.note.${agent}`)}</span></p>}
      {ready ? <p className="agents-command" data-testid="agents-command" data-state={ready}><span className={`dot is-${ready === "ready" ? "ok" : "warn"}`} aria-hidden="true" />{t(`agents.command.${ready}`, { version: command?.version ?? "" })}</p> : null}
    </Panel>
  );
}

function Line({ title, hint, warn = false, children }: { title: string; hint: string; warn?: boolean; children: ReactNode }) {
  return <div className="agents-row"><div className="set-label"><strong>{title}</strong><span className={warn ? "is-warn" : undefined}>{hint}</span></div>{children}</div>;
}

function Permissions({ profile, apps, state, saving, save }: { profile: Profile; apps: readonly string[]; state: AgentState; saving: boolean; save: (next: AgentPermissions) => Promise<void> }) {
  const t = useT();
  const { permissions: now, problem } = state;
  // Yeni sürümün dosyasını bu sürüm yazamaz; okunamayan da yazılamaz sayılır.
  const locked = saving || problem === "newer" || problem === "unreadable";
  const list = choices(apps, now);
  return (
    <Panel icon="shield" title={t("agents.can")} note={profile.name} testId="agents-permissions">
      {state.saved || problem ? null : <p className="agents-never" data-testid="agents-unsaved"><LineIcon name="lock" /><span>{t("agents.unsaved")}</span></p>}
      {problem ? <p className="operation-message is-bad" role="alert" data-testid="agents-problem">{t(`agents.problem.${problem}`)}</p> : null}
      {SWITCHES.map((action) => (
        <Line key={action} title={t(`agents.${action}`)} hint={t(`agents.${action}_hint`)}>
          <button type="button" role="switch" className="switch" aria-checked={now[action]} aria-label={t(`agents.${action}`)} disabled={locked} onClick={() => void save(toggled(now, action))} data-testid={`agents-switch-${action}`} />
        </Line>
      ))}
      <Line title={t("agents.apps")} hint={t(list.length === 0 ? "agents.no_apps" : needsApp(now) ? "agents.pick_app" : "agents.apps_hint")} warn={needsApp(now)}>
        <div className="agents-apps">
          {list.map((app) => (
            <button type="button" className="chip agents-app" key={app} aria-pressed={now.apps.includes(app)} disabled={locked} onClick={() => void save(withApp(now, app))} data-testid={`agents-app-${app}`}>
              {now.apps.includes(app) ? <LineIcon name="check" size={12} /> : null}{app}
            </button>
          ))}
        </div>
      </Line>
      <p className="agents-never"><LineIcon name="lock" /><span>{t("agents.never")}</span></p>
      <p className="agents-never"><LineIcon name="info" /><span>{t("agents.limit")}</span></p>
    </Panel>
  );
}

function Work({ entries }: { entries: readonly AgentEntry[] }) {
  const t = useT();
  const language = useLanguage();
  const [all, setAll] = useState(false);
  const shown = all ? entries : entries.slice(0, SHORT_LIST);
  return (
    <Panel icon="clock" title={t("agents.recent")} flush testId="agents-work" actions={entries.length > SHORT_LIST ? (
      <button type="button" className="btn btn-ghost" aria-expanded={all} onClick={() => setAll(!all)} data-testid="agents-all"><LineIcon name="list" />{t(all ? "agents.less" : "agents.all")}</button>
    ) : null}>
      {entries.length === 0 ? <p className="meta">{t("agents.nothing")}</p> : (
        <div className="table-wrap">
          <table className="data-table stack-table agents-table">
            <thead className="visually-hidden"><tr><th>{t("agents.col.when")}</th><th>{t("agents.col.agent")}</th><th>{t("agents.col.work")}</th><th>{t("agents.col.app")}</th><th>{t("agents.col.result")}</th></tr></thead>
            <tbody>
              {shown.map((e) => (
                <tr key={e.id} data-testid="agents-entry" data-outcome={e.outcome}>
                  <td title={formatTime(e.at, language)}>{relativeTime(e.at, Date.now(), language)}</td>
                  <td><strong>{agentName(e.agent) || t("agents.unnamed")}</strong></td>
                  <td>{isKnownTool(e.tool) ? t(`agents.tool.${e.tool}`) : e.tool}</td>
                  <td>{e.app || "—"}</td>
                  <td><span className={`pill is-${OUTCOMES[e.outcome]}`}><span className="pill-dot" aria-hidden="true" />{t(`agents.outcome.${e.outcome}`)}</span></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Panel>
  );
}

function ServerAgents({ profile, rows }: { profile: Profile; rows: readonly Row[] }) {
  const t = useT();
  const { state, error, saving, save } = useAgents(profile.target);
  const apps = rows.filter((row) => row.profile?.target === profile.target).map((row) => row.name);
  return (
    <div className="agents">
      {error ? <p className="operation-message is-bad" role="alert" data-testid="agents-error">{error}</p> : null}
      {state ? <>
        <Permissions profile={profile} apps={apps} state={state} saving={saving} save={save} />
        <Work entries={state.entries} />
      </> : error ? null : <p className="meta" role="status">{t("resource.loading")}</p>}
    </div>
  );
}

/** MCP ile bağlanan yardımcılar: bağlama komutu, izinler ve yaptıkları (K-208). */
export function AgentsScreen({ profiles, rows }: Props) {
  const t = useT();
  const [picked, setPicked] = useState("");
  const profile = profiles.find((p) => p.target === picked) ?? profiles[0];
  // Komut bütün sunucular için tek; seçici yalnız izinleri ve işleri değiştirir.
  return (
    <div className="screen" data-testid="screen-agents">
      <PageHead icon="brain" title={t("nav.agents")} note={t("agents.subtitle")}>
        {profile && profiles.length > 1 ? profiles.length <= SIDE_BY_SIDE ? (
          <Segmented label={t("agents.server")} value={profile.target} onChange={setPicked} options={profiles.map((p) => ({ value: p.target, label: p.name, testId: `agents-server-${p.target}` }))} />
        ) : (
          <select className="sel" aria-label={t("agents.server")} value={profile.target} onChange={(e) => setPicked(e.target.value)} data-testid="agents-server">
            {profiles.map((p) => <option key={p.target} value={p.target}>{p.name}</option>)}
          </select>
        ) : null}
      </PageHead>
      {profile ? <Connect /> : null}
      {profile ? <ServerAgents key={profile.target} profile={profile} rows={rows} /> : <p className="meta" data-testid="agents-empty">{t("agents.no_server")}</p>}
    </div>
  );
}
