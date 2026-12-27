import { useCallback } from "react";

import { bridge } from "../bridge.ts";
import { useConsoleCommand } from "../hooks/useConsoleCommand.ts";
import { useManagementQuery } from "../hooks/useManagementQuery.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import { SIGN_IN_POLICIES } from "../lib/sign-in.ts";
import { SetRow } from "./SetRow.tsx";

/**
 * Sunucuya ne sıklıkla giriş yapılacağı (K-177). Seçmek komutu konsola yazar:
 * onay ve kod orada sorulur. revision, konsoldan çalışan komut bitince artar.
 */
export function SignInCard({ target, revision }: { target: string; revision: number }) {
  const t = useT();
  const toConsole = useConsoleCommand();
  const load = useCallback(() => bridge.signIn(target), [target, revision]);
  const { data, error } = useManagementQuery(load);
  return (
    <section className="panel" data-testid="sign-in">
      <div className="panel-head">
        <div>
          <h2 className="section-title">{t("signin.title")}</h2>
          <p className="panel-sub">{t("signin.body")}</p>
        </div>
      </div>
      <div className="well sign-in-rows">
        {error ? <p className="operation-message is-bad" role="alert">{error}</p> : null}
        {SIGN_IN_POLICIES.map((policy) => {
          const old = policy === "7d" && data?.upgrade === true;
          return (
            <SetRow key={policy} title={t(`signin.${policy}`)} hint={old ? t("signin.upgrade") : t(`signin.${policy}_risk`)}>
              {data?.policy === policy ? (
                <span className="pill" data-testid="sign-in-current">{t("signin.current")}</span>
              ) : (
                <button type="button" className="btn btn-ghost" disabled={!data || old} onClick={() => toConsole(`session policy ${policy}`)} data-testid={`sign-in-${policy}`}>
                  {t("signin.choose")}
                </button>
              )}
            </SetRow>
          );
        })}
      </div>
    </section>
  );
}
