import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { autoView, checkError, outcomeKey } from "../lib/auto-deploy.ts";
import { formatTime } from "../lib/format.ts";
import type { ManagedApp } from "../lib/types.ts";
import { LineIcon } from "./LineIcon.tsx";

export function AutoDeployMark({ mark }: { mark: ReturnType<typeof autoView>["mark"] }) {
  const t = useT();
  if (!mark) return null;
  const tone = mark === "failed" ? "bad" : mark === "paused" ? "warn" : "muted";
  return <span className={`badge is-${tone}`}>{t(`auto.mark.${mark}`)}</span>;
}

export function AutoDeployPanel({ app, pending, prepare }: {
  app: ManagedApp; pending: boolean; prepare: (line: string) => void;
}) {
  const t = useT();
  const language = useLanguage();
  const { state, action } = autoView(app);
  const { auto_deploy: a, spec } = app;
  const branch = spec.git_branch;
  return (
    <section className="panel" data-testid="auto-deploy">
      <div className="panel-head">
        <h2 className="section-title">{t("auto.title")}</h2>
        <span className="meta operation-message">{t(`auto.state.${state}`, { branch })}</span>
        {action && <div className="panel-actions">
          <button type="button" className="btn btn-ghost" data-testid="app-auto-deploy" disabled={pending}
            onClick={() => prepare(`app auto-deploy ${action === "off" ? "off" : "on"} ${spec.app_id}`)}>
            <LineIcon name="terminal" />{t(`auto.action.${action}`)}
          </button>
          {action === "again" && <button type="button" className="btn btn-ghost" data-testid="app-auto-deploy-disable" disabled={pending}
            onClick={() => prepare(`app auto-deploy off ${spec.app_id}`)}>
            <LineIcon name="terminal" />{t("auto.action.off")}
          </button>}
        </div>}
      </div>
      {a && action && <div className="well">
        {action !== "off" && <p className="scope-note">{t("auto.warning", { branch })}</p>}
        <dl className="rows">
          <div className="row"><dt>{t("auto.checked")}</dt><dd>{formatTime(a.checked_at, language)}</dd></div>
          {a.check_error && <div className="row"><dt>{t("auto.error")}</dt><dd className="is-bad">{checkError(a.check_error, t)}</dd></div>}
          <div className="row"><dt>{t("auto.attempt")}</dt><dd>{a.attempt_sha ?
            <><span className="mono">{a.attempt_sha.slice(0, 12)}</span> · {t(`auto.outcome.${outcomeKey(a.outcome)}`)} · {formatTime(a.attempted_at, language)}</> : "—"}
          </dd></div>
        </dl>
      </div>}
    </section>
  );
}
