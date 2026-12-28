import type { Profile } from "../bridge.ts";
import { ServerCards } from "../components/ServerCards.tsx";
import { SetupHelp } from "../components/SetupHelp.tsx";
import { useFleetResources } from "../hooks/useFleetResources.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import { summarize, type FleetCard } from "../lib/fleet.ts";
import type { Platform } from "../lib/providers.ts";
import { LineIcon } from "../components/LineIcon.tsx";
import { PageHead } from "../components/PageHead.tsx";

interface Props {
  profiles: readonly Profile[];
  cards: readonly FleetCard[];
  clientVersion: string | null;
  onOpen: (target: string) => void;
  onNewApp: (target: string) => void;
  onLogin: (name: string) => void;
  onEdit: (target: string) => void;
  onAdd: () => void;
  platforms: readonly Platform[];
  onPlatform: (platform: Platform) => void;
}

function useSummary(cards: readonly FleetCard[]): string {
  const t = useT();
  const s = summarize(cards);
  const parts = [t("fleet.sum_servers", { count: s.servers }), t("fleet.sum_ready", { count: s.ready })];
  if (s.warning > 0) parts.push(t("fleet.sum_warning", { count: s.warning }));
  if (s.signIn > 0) parts.push(t("fleet.sum_sign_in", { count: s.signIn }));
  if (s.failed > 0) parts.push(t("fleet.sum_failed", { count: s.failed }));
  if (s.apps !== null) {
    const apps = t("fleet.app_count", { count: s.apps });
    parts.push(s.appsPartial ? t("fleet.partial", { apps }) : apps);
  }
  return parts.join(" · ");
}

/** Kart ölçerlerinin yoklama aralığı (K-166). */
const METER_POLL_MS = 5_000;

/** Uygulamanın açılış ekranı: bütün sunucular, sağlayıcıya göre gruplu. */
export function ServersScreen({ profiles, cards, clientVersion, onOpen, onNewApp, onLogin, onEdit, onAdd, platforms, onPlatform }: Props) {
  const t = useT();
  const summary = useSummary(cards);
  // Yalnız bağlı sunucular: erişilemeyen ya da giriş bekleyene her turda bağlanılmaz.
  const meters = useFleetResources(cards.filter((c) => c.state === "ready").map((c) => c.profile.target), METER_POLL_MS);
  return (
    <div className="screen" data-testid="screen-servers">
      <PageHead icon="server" title={t("nav.servers")} note={summary} summary noteId="fleet-summary">
        <div className="head-actions">
          <button type="button" className="btn btn-primary" onClick={onAdd} data-testid="server-add"><LineIcon name="machine" />{t("fleet.add")}</button>
        </div>
      </PageHead>
      <section data-testid="servers-section">
        {profiles.length === 0 ? <SetupHelp /> : null}
        {profiles.length > 0 || platforms.length > 0 ? <ServerCards cards={cards} clientVersion={clientVersion} meters={meters} onOpen={onOpen} onNewApp={onNewApp} onLogin={onLogin} onEdit={onEdit} platforms={platforms} onPlatform={onPlatform} /> : null}
      </section>
    </div>
  );
}
