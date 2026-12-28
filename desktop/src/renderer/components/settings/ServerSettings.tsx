import type { Profile } from "../../bridge.ts";
import { useT } from "../../i18n/I18nProvider.tsx";
import { providerView } from "../../lib/providers.ts";
import { BrandTile } from "../BrandTile.tsx";
import { LineIcon } from "../LineIcon.tsx";
import { Panel } from "../Panel.tsx";

/** Kayıtlı sunucular; kaldırmak sunucuya dokunmaz. */
export function ServerSettings({ profiles, onRemove }: { profiles: readonly Profile[]; onRemove: (target: string) => void }) {
  const t = useT();
  return (
    <Panel icon="server" title={t("settings.servers")}>
        <p className="hint">{t("settings.servers_hint")}</p>
        {profiles.length === 0 ? <span className="empty">{t("settings.no_servers")}</span> : profiles.map((p) => {
          const view = providerView(p.provider ?? "");
          return (
            <div className="set-line" key={p.target}>
              <BrandTile icon={view.icon} color={view.color} ink={view.ink} size="sm" />
              <div className="set-label"><strong>{p.name}</strong><span className="mono">{p.target}</span></div>
              <button type="button" className="btn btn-ghost" onClick={() => onRemove(p.target)} aria-label={t("settings.remove_server", { target: p.target })} data-testid={`remove-${p.target}`}>
                <LineIcon name="trash" />
                {t("settings.remove")}
              </button>
            </div>
          );
        })}
    </Panel>
  );
}
