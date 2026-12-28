import { useMemo } from "react";

import { THEMES } from "../../../shared/appearance.ts";
import { useAppearance } from "../../appearance/AppearanceProvider.tsx";
import { useLanguage, useT } from "../../i18n/I18nProvider.tsx";
import { nearestWeight, weightsOf } from "../../lib/fonts.ts";
import { formatCount } from "../../lib/format.ts";
import { LANGUAGES } from "../../lib/languages.ts";
import { FontPicker } from "../FontPicker.tsx";
import { Segmented } from "../Segmented.tsx";
import { SetRow } from "../SetRow.tsx";
import { LineIcon } from "../LineIcon.tsx";

/** Tema, dil ve yazı tipleri; hepsi bu bilgisayarda kalır. */
export function AppearanceSettings() {
  const t = useT();
  const language = useLanguage();
  const { appearance: a, theme, glassAvailable, families, fontsListed, update, reset } = useAppearance();
  const names = useMemo(() => [...families.keys()].sort((x, y) => x.localeCompare(y)), [families]);
  const uiFaces = families.get(a.uiFont.family) ?? [];
  const codeFaces = families.get(a.codeFont.family) ?? [];
  return (
    <section>
      <h2 className="section-title">{t("settings.appearance")}</h2>
      <div className="set-card">
        <SetRow title={t("settings.theme")} hint={t(glassAvailable ? "settings.theme_hint" : "settings.theme_hint_no_glass")}>
          <Segmented
            label={t("settings.theme")}
            value={theme}
            options={THEMES.map((name) => ({ value: name, label: t(`theme.${name}`), testId: `theme-${name}` }))}
            onChange={(next) => update({ theme: next })}
          />
        </SetRow>
        <SetRow title={t("settings.language")} hint={t("settings.language_hint")}>
          <Segmented
            label={t("settings.language")}
            value={a.language}
            options={LANGUAGES.map((l) => ({ value: l.code, label: l.name, testId: `lang-${l.code}` }))}
            onChange={(lang) => update({ language: lang })}
          />
        </SetRow>
        <SetRow title={t("settings.ui_font")} hint={t("settings.ui_font_hint")}>
          <FontPicker
            families={names}
            family={a.uiFont.family}
            weight={nearestWeight(uiFaces, a.uiFont.weight)}
            weights={weightsOf(uiFaces)}
            defaultLabel={t("font.default")}
            label={t("settings.ui_font")}
            weightLabel={t("font.weight_of", { font: t("settings.ui_font") })}
            onFamily={(family) => update({ uiFont: { family, weight: nearestWeight(families.get(family) ?? [], 400) } })}
            onWeight={(weight) => update({ uiFont: { family: a.uiFont.family, weight } })}
            testId="ui-font"
          />
        </SetRow>
        <SetRow title={t("settings.code_font")} hint={t("settings.code_font_hint")}>
          <FontPicker
            families={names}
            family={a.codeFont.family}
            weight={nearestWeight(codeFaces, a.codeFont.weight)}
            weights={weightsOf(codeFaces)}
            defaultLabel={t("font.default")}
            label={t("settings.code_font")}
            weightLabel={t("font.weight_of", { font: t("settings.code_font") })}
            onFamily={(family) => update({ codeFont: { family, weight: nearestWeight(families.get(family) ?? [], 400) } })}
            onWeight={(weight) => update({ codeFont: { family: a.codeFont.family, weight } })}
            testId="code-font"
          />
        </SetRow>
        <p className="font-note" data-testid="font-note">
          {fontsListed
            ? t("font.families", { count: names.length, n: formatCount(names.length, language) })
            : t("font.unavailable")}
        </p>
        <SetRow title={t("settings.reset_group")} hint={t("settings.reset_hint")}>
          <button type="button" className="btn btn-ghost" onClick={reset} data-testid="reset"><LineIcon name="rollback" />{t("settings.reset")}</button>
        </SetRow>
      </div>
    </section>
  );
}
