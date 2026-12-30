import { useState, type FormEvent } from "react";

import { useT } from "../i18n/I18nProvider.tsx";
import { buildChoice, repositoryKey, suggestedBuild } from "../lib/builds.ts";
import { newAppDraft, specToDraft, validateAppDraft, vynkChoice, withBuild, withSource, type AppDraft } from "../lib/management.ts";
import type { AppSpec } from "../lib/types.ts";
import { useBuildCheck } from "../hooks/useBuildCheck.ts";
import { BuildFields } from "./BuildFields.tsx";
import { LineIcon } from "./LineIcon.tsx";
import { Segmented } from "./Segmented.tsx";
import { VynkPicker } from "./VynkPicker.tsx";

export function AppForm({ target, original, pending, error, onSave, onCancel }: { target: string; original?: AppSpec; pending: boolean; error: string | null; onSave: (draft: AppDraft) => void; onCancel?: () => void }) {
  const t = useT();
  const [draft, setDraft] = useState<AppDraft>(() => original ? specToDraft(original) : newAppDraft());
  const [submitted, setSubmitted] = useState(false);
  const check = useBuildCheck(target);
  const [chosen, setChosen] = useState(!!original);
  const validation = validateAppDraft(draft, !!original);
  const fromImage = draft.source === "image";
  const field = (key: Exclude<keyof AppDraft, "vynk">, label: string, immutable = false, numeric = false) => (
    <label className="form-field" key={key}>{t(label)}
      <input className={numeric ? "field" : "field mono"} value={draft[key]} disabled={pending || (!!original && immutable)} inputMode={numeric ? "numeric" : undefined} spellCheck={false} autoComplete="off" onChange={(event) => setDraft((prev) => ({ ...prev, [key]: event.target.value }))} data-testid={`app-${key}`} />
    </label>
  );
  const choice = buildChoice(draft, original);
  const repository = choice && !original ? repositoryKey(draft) : "";
  const unchecked = repository !== "" && check.key !== repository;
  const inspect = async () => {
    const info = await check.run(repository, draft);
    if (info && !chosen) setDraft((prev) => repositoryKey(prev) === repository ? withBuild(prev, suggestedBuild(info)) : prev);
  };
  const waiting = check.loading && !chosen;
  const submit = (event: FormEvent) => {
    event.preventDefault();
    setSubmitted(true);
    if (validation || pending || waiting) return;
    // Enter ile gelindiyse depoya daha bakılmamıştır: önce ne kurulacağı görünsün.
    if (unchecked && !chosen) void inspect(); else onSave(draft);
  };
  const seen = check.key === repository;
  return (
    <form className="app-form" onSubmit={submit} data-testid="app-form">
      {!original ? <Segmented label={t("form.source")} value={draft.source} disabled={pending} onChange={(source) => setDraft((prev) => withSource(prev, source))}
        options={[{ value: "repository", label: t("form.source_repository"), testId: "app-source-repository" }, { value: "image", label: t("form.source_image"), testId: "app-source-image" }]} /> : null}
      <div className="form-grid" onBlur={() => { if (unchecked && !pending) void inspect(); }}>
        {field("appId", "form.app_id", true)}{field("domain", "form.domain")}
        {fromImage ? <>
          {field("image", "form.image")}{field("imageUser", "form.image_user", false, true)}
        </> : <>
          {field("gitHost", "form.git_host", true)}{field("gitOwner", "form.git_owner", true)}
          {field("gitRepo", "form.git_repo", true)}{field("gitBranch", "form.branch")}
          {choice ? null : field("dockerfilePath", "form.dockerfile", true)}
        </>}
        {field("containerPort", fromImage && !original ? "form.image_port" : "form.port", true, true)}
        {field("replicas", "form.replicas", false, true)}{field("healthPath", "form.health")}
        {!original ? <>{field("memoryMiB", "form.memory", false, true)}{field("cpuMillis", "form.cpu", false, true)}{field("blkioWeight", "form.io", false, true)}</> : null}
      </div>
      {choice ? <BuildFields draft={draft} disabled={pending} info={seen ? check.info : null} checking={check.loading && seen} error={seen ? check.error : null} editing={!!original}
        dockerfile={field("dockerfilePath", "form.dockerfile", true)} onChange={(change) => setDraft((prev) => ({ ...prev, ...change }))}
        onBuild={(build) => { setChosen(true); setDraft((prev) => withBuild(prev, build)); }} /> : null}
      {fromImage ? <p className="scope-note" data-testid="app-image-note">{t(original ? "form.image_next" : "form.image_hint")}</p> : null}
      <p className="scope-note">{original ? t("form.update_scope") : t("form.create_scope")}</p>
      {original ? <section className="environment-names"><h3 className="label">{t("form.existing_env")}</h3><p className="mono operation-message" data-testid="app-existing-env">{Object.keys(original.env).join(", ") || t("form.no_env")}</p><p className="scope-note">{t("form.env_preserved")}</p></section> : null}
      <div className="form-grid">
        <label className="form-field">{t("form.env")}<textarea className="field mono" rows={4} value={draft.envText} disabled={pending} spellCheck={false} onChange={(event) => setDraft((prev) => ({ ...prev, envText: event.target.value }))} data-testid="app-envText" /><span className="hint">{t("form.env_hint")}</span></label>
        <label className="form-field">{t("form.volumes")}<textarea className="field mono" rows={4} value={draft.volumesText} disabled={pending} spellCheck={false} onChange={(event) => setDraft((prev) => ({ ...prev, volumesText: event.target.value }))} data-testid="app-volumesText" /><span className="hint">{t("form.volumes_hint")}</span></label>
      </div>
      <VynkPicker value={draft.vynk} disabled={pending} onChange={(vynk) => setDraft((prev) => ({ ...prev, vynk }))} />
      {original ? <label className="form-field">{t("form.env_remove")}<textarea className="field mono" rows={2} value={draft.envRemoveText} disabled={pending} spellCheck={false} onChange={(event) => setDraft((prev) => ({ ...prev, envRemoveText: event.target.value }))} data-testid="app-envRemoveText" /><span className="hint">{t("form.env_remove_hint")}</span></label> : null}
      <p className="scope-note">{t("form.volumes_scope")}</p>
      {submitted && validation ? <p className="operation-message is-bad" role="alert" data-testid="form-validation">{t(validation)}</p> : null}
      {error ? <p className="operation-message is-bad" role="alert" data-testid="form-error">{error}</p> : null}
      {pending && vynkChoice(draft) ? <p className="scope-note" role="status">{t("vynk.waiting")}</p> : null}
      <div className="form-actions">
        {onCancel ? <button type="button" className="btn btn-ghost" disabled={pending} onClick={onCancel} data-testid="app-form-cancel">{t("action.cancel")}</button> : null}
        <button type="submit" className="btn btn-primary" disabled={pending || waiting} data-testid="app-save"><LineIcon name="check" />{pending ? t("operation.running") : original ? t("action.save") : t("action.create")}</button>
      </div>
    </form>
  );
}
