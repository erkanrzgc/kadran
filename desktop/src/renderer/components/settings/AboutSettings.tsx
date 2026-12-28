import { useT } from "../../i18n/I18nProvider.tsx";
import { versionLabel } from "../../lib/format.ts";
import type { VersionPayload } from "../../lib/types.ts";

/** Bu bilgisayardaki sürüm. */
export function AboutSettings({ version }: { version: VersionPayload | null }) {
  const t = useT();
  return (
    <section>
      <h2 className="section-title">{t("settings.about")}</h2>
      <div className="set-card">
        <p className="hint">{t("settings.about_hint")}</p>
        <span className="about mono" data-testid="about">
          {t("about.line", { version: version ? versionLabel(version.version) : "…", protocol: version ? version.protocol : "…" })}
        </span>
      </div>
    </section>
  );
}
