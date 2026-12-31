import type { ReactNode } from "react";

import { useT } from "../i18n/I18nProvider.tsx";
import { BUILD_KINDS, hasStart, type BuildInfo } from "../lib/builds.ts";
import type { AppDraft } from "../lib/management.ts";
import { Segmented } from "./Segmented.tsx";

interface Props {
  draft: AppDraft;
  disabled: boolean;
  /** Sunucunun bu depoda bulduğu; sorulmadıysa null. */
  info: BuildInfo | null;
  checking: boolean;
  error: string | null;
  editing: boolean;
  dockerfile: ReactNode;
  onBuild: (build: AppDraft["build"]) => void;
  onChange: (change: Partial<AppDraft>) => void;
}

/** Dockerfile depodan mı gelsin, Kadran mı yazsın (K-209). */
export function BuildFields({ draft, disabled, info, checking, error, editing, dockerfile, onBuild, onChange }: Props) {
  const t = useT();
  const auto = draft.build === "auto";
  const found = info?.supported && !info.problem && info.kind !== "dockerfile" ? info : null;
  const note = (): string => {
    if (checking) return t("form.build_checking");
    if (info && !info.supported) return t("form.build_old");
    if (info?.problem) return info.problem;
    if (info?.kind === "dockerfile") return t("form.build_found");
    if (found) return t("form.build_detected", { type: t(`form.kind.${found.kind}`) });
    return editing ? t("form.build_next") : t("form.build_hint");
  };
  return (
    <div className="build-pick" data-testid="app-build">
      <Segmented label={t("form.build")} value={draft.build} disabled={disabled} onChange={onBuild}
        options={[{ value: "auto", label: t("form.build_auto"), testId: "app-build-auto" }, { value: "dockerfile", label: t("form.build_dockerfile"), testId: "app-build-dockerfile" }]} />
      {error ? <p className="operation-message is-bad" role="alert" data-testid="app-build-error">{error}</p>
        : <p className="scope-note" role="status" data-testid="app-build-note">{note()}</p>}
      <div className="form-grid">
        {auto ? <>
          <label className="form-field">{t("form.build_type")}
            <select className="sel" value={draft.buildKind} disabled={disabled} onChange={(e) => onChange({ buildKind: e.target.value })} data-testid="app-buildKind">
              <option value="">{found ? t("form.build_detect_as", { type: t(`form.kind.${found.kind}`) }) : t("form.build_detect")}</option>
              {BUILD_KINDS.map((kind) => <option key={kind} value={kind}>{t(`form.kind.${kind}`)}</option>)}
            </select>
          </label>
          {hasStart(draft.buildKind || found?.kind || "") ? <label className="form-field">{t("form.build_start")}
            <input className="field mono" value={draft.buildStart} disabled={disabled} spellCheck={false} autoComplete="off"
              placeholder={found?.start || t("form.build_start_empty")} onChange={(e) => onChange({ buildStart: e.target.value })} data-testid="app-buildStart" />
          </label> : null}
        </> : dockerfile}
      </div>
    </div>
  );
}
