import { useMemo, type ReactNode } from "react";

import { bridge, type Profile } from "../bridge.ts";
import { BrandTile } from "../components/BrandTile.tsx";
import { LineIcon, type LineIconName } from "../components/LineIcon.tsx";
import { PageHead } from "../components/PageHead.tsx";
import { RefreshButton } from "../components/RefreshButton.tsx";
import { useFleetGitHub, useFleetGitLab } from "../hooks/useFleetGitHub.ts";
import { useManagementQuery } from "../hooks/useManagementQuery.ts";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import type { FleetCard } from "../lib/fleet.ts";
import { relativeTime } from "../lib/format.ts";
import { channelActions, channelRow, CHANNELS, CLOUDFLARE_TEXT, gitlabActions, notifyLine, type Channel, type CloudflareState, type GitHubRow, type GitLabRow, type ServerRow } from "../lib/integrations.ts";
import { providerView } from "../lib/providers.ts";

interface Props {
  profiles: readonly Profile[];
  cards: readonly FleetCard[];
  /** Kanalların durumu `status` ile gelir. */
  onRefresh: () => void;
  /** Konsolda GitHub, GitLab ya da Cloudflare bağlantısını ya da oturumu değiştiren bir komut bitince artar. */
  revision: number;
  prepare: (name: string, line: string) => void;
  onGitHub: (target: string) => void;
  onLogin: (name: string) => void;
}

const SERVICES = {
  github: { name: "GitHub", color: "#24292f" },
  gitlab: { name: "GitLab", color: "#fc6d26" },
  telegram: { name: "Telegram", color: "#26a5e4" },
  gmail: { name: "Gmail", color: "#ea4335" },
  discord: { name: "Discord", color: "#5865f2" },
  slack: { name: "Slack", color: "#4a154b" },
  cloudflare: { name: "Cloudflare", color: "#f6821f" },
} as const;

const ACTION_ICONS = { connect: "link", renew: "refresh", test: "play", off: "trash" } as const satisfies Record<string, LineIconName>;

function ServiceCard({ service, children }: { service: keyof typeof SERVICES; children: ReactNode }) {
  const t = useT();
  const { name, color } = SERVICES[service];
  return (
    <article className="kart integration-card" data-testid={`integration-${service}`}>
      <div className="kart-bas">
        {service === "github" ? <BrandTile icon={service} color={color} ink="#fff" /> : <span className="logo-tile"><img src={`./logos/${service}.svg`} alt="" /></span>}
        <span className="kart-kim">
          <span className="kart-ad"><span lang="en">{name}</span></span>
          <span className="sag-ad">{t(`integrations.about.${service}`)}</span>
        </span>
      </div>
      <div className="kart-ic">{children}</div>
    </article>
  );
}

function Row({ row, provider, detail, children }: { row: ServerRow; provider: string | undefined; detail: string; children: ReactNode }) {
  const t = useT();
  const view = providerView(provider ?? "");
  const text = [t(row.text), detail].filter(Boolean).join(" · ");
  return (
    <div className="integration-row" data-state={row.state}>
      <BrandTile icon={view.icon} color={view.color} ink={view.ink} size="sm" />
      <div className="integration-who">
        <span className="integration-server" title={row.name}>{row.name}</span>
        <span className="integration-state" title={text}><span className={`dot is-${row.tone}`} aria-hidden="true" />{text}</span>
      </div>
      <div className="integration-actions">{children}</div>
    </div>
  );
}

function LoginButton({ row, service, onLogin }: { row: ServerRow; service: string; onLogin: (name: string) => void }) {
  const t = useT();
  return <button type="button" className="btn btn-ghost" aria-label={`${t("integrations.login")}: ${row.name}`} onClick={() => onLogin(row.name)} data-testid={`integration-login-${service}-${row.target}`}><LineIcon name="lock" />{t("integrations.login")}</button>;
}

function ChannelCard({ channel, cards, prepare, onLogin }: { channel: Channel } & Pick<Props, "cards" | "prepare" | "onLogin">) {
  const t = useT();
  const language = useLanguage();
  return (
    <ServiceCard service={channel}>
      {cards.map((card) => {
        const row = channelRow(card, channel);
        const detail = row.lastSent === null ? "" : t("integrations.last_sent", { age: relativeTime(new Date(row.lastSent).toISOString(), Date.now(), language) });
        return (
          <Row key={row.target} row={row} provider={card.profile.provider} detail={detail}>
            {row.state === "totp" ? <LoginButton row={row} service={channel} onLogin={onLogin} /> : null}
            {channelActions(row.state).map((action) => action === "connect" ? (
              <button type="button" className="btn btn-ghost" key={action} aria-label={`${t("integrations.action.connect")}: ${SERVICES[channel].name}, ${row.name}`} onClick={() => prepare(row.name, notifyLine.connect(channel))} data-testid={`integration-connect-${channel}-${row.target}`}><LineIcon name={ACTION_ICONS.connect} />{t("integrations.action.connect")}</button>
            ) : (
              <button type="button" className="icon-btn" key={action} title={t(`integrations.action.${action}`)} aria-label={`${t(`integrations.action.${action}`)}: ${SERVICES[channel].name}, ${row.name}`} onClick={() => prepare(row.name, notifyLine[action](channel))} data-testid={`integration-channel-${action}-${channel}-${row.target}`}><LineIcon name={ACTION_ICONS[action]} size={13} /></button>
            ))}
          </Row>
        );
      })}
    </ServiceCard>
  );
}

function GitHubCard({ rows, loading, profiles, onGitHub, onLogin }: { rows: readonly GitHubRow[] | null; loading: boolean } & Pick<Props, "profiles" | "onGitHub" | "onLogin">) {
  const t = useT();
  return (
    <ServiceCard service="github">
      {loading || !rows ? <p className="meta" role="status">{t("resource.loading")}</p> : rows.map((row) => (
        <Row key={row.target} row={row} provider={profiles.find((p) => p.target === row.target)?.provider} detail={row.login}>
          {row.state === "totp" ? <LoginButton row={row} service="github" onLogin={onLogin} /> : null}
          {row.state === "ok" || row.state === "pending" || row.state === "failed" || row.state === "off" ? (
            <button type="button" className="btn btn-ghost" aria-label={`${t(row.state === "off" ? "integrations.action.connect" : "integrations.open")}: GitHub, ${row.name}`} onClick={() => onGitHub(row.target)} data-testid={`integration-github-${row.target}`}>
              <LineIcon name={row.state === "off" ? "link" : "next"} />{t(row.state === "off" ? "integrations.action.connect" : "integrations.open")}
            </button>
          ) : null}
        </Row>
      ))}
    </ServiceCard>
  );
}

/** Anahtar yalnız konsoldaki gizli istemde sorulur; düğmeler komutu yazar (K-215). */
function GitLabCard({ rows, loading, profiles, prepare, onLogin }: { rows: readonly GitLabRow[] | null; loading: boolean } & Pick<Props, "profiles" | "prepare" | "onLogin">) {
  const t = useT();
  return (
    <ServiceCard service="gitlab">
      {loading || !rows ? <p className="meta" role="status">{t("resource.loading")}</p> : rows.map((row) => (
        <Row key={row.target} row={row} provider={profiles.find((p) => p.target === row.target)?.provider} detail={row.expires && t("integrations.gitlab_until", { date: row.expires })}>
          {row.state === "totp" ? <LoginButton row={row} service="gitlab" onLogin={onLogin} /> : null}
          {gitlabActions(row.state).map((action) => action === "connect" ? (
            <button type="button" className="btn btn-ghost" key={action} aria-label={`${t("integrations.action.connect")}: GitLab, ${row.name}`} onClick={() => prepare(row.name, "gitlab connect")} data-testid={`integration-gitlab-connect-${row.target}`}><LineIcon name={ACTION_ICONS.connect} />{t("integrations.action.connect")}</button>
          ) : (
            <button type="button" className="icon-btn" key={action} title={t(`integrations.action.${action}`)} aria-label={`${t(`integrations.action.${action}`)}: GitLab, ${row.name}`} onClick={() => prepare(row.name, action === "off" ? "gitlab disconnect" : "gitlab connect")} data-testid={`integration-gitlab-${action}-${row.target}`}><LineIcon name={ACTION_ICONS[action]} size={13} /></button>
          ))}
        </Row>
      ))}
      <p className="meta">{t("integrations.gitlab_how")}</p>
    </ServiceCard>
  );
}

const SHOWN_DOMAINS = 6;

/** Anahtar bu bilgisayarda durduğu için tek satır: sunucu başına değil (K-198). */
function CloudflareCard({ state, error, server, prepare }: { state: CloudflareState | null; error: string | null; server: string } & Pick<Props, "prepare">) {
  const t = useT();
  if (!state) return <ServiceCard service="cloudflare"><p className="meta" role="status">{error ?? t("resource.loading")}</p></ServiceCard>;
  const { tone, text } = CLOUDFLARE_TEXT[state.state];
  const rest = state.domains.length - SHOWN_DOMAINS;
  return (
    <ServiceCard service="cloudflare">
      <div className="integration-row" data-state={state.state}>
        <div className="integration-who">
          <span className="integration-server">{t("integrations.this_computer")}</span>
          <span className="integration-state"><span className={`dot is-${tone}`} aria-hidden="true" />{t(text)}</span>
        </div>
        <div className="integration-actions">
          {state.state === "off" || state.state === "refused" ? (
            <button type="button" className="btn btn-ghost" aria-label={`${t("integrations.action.connect")}: Cloudflare`} onClick={() => prepare(server, "cloudflare connect")} data-testid="integration-cloudflare-connect"><LineIcon name="link" />{t("integrations.action.connect")}</button>
          ) : null}
          {state.state === "off" ? null : (
            <button type="button" className="icon-btn" title={t("integrations.action.off")} aria-label={`${t("integrations.action.off")}: Cloudflare`} onClick={() => prepare(server, "cloudflare disconnect")} data-testid="integration-cloudflare-off"><LineIcon name="trash" size={13} /></button>
          )}
        </div>
      </div>
      {state.domains.length > 0 ? (
        <div className="integration-domains" data-testid="integration-cloudflare-domains">
          {state.domains.slice(0, SHOWN_DOMAINS).map((name) => <span className="chip" key={name} title={name} dir="auto">{name}</span>)}
          {rest > 0 ? <span className="chip" title={state.domains.slice(SHOWN_DOMAINS).join(", ")}>{`+${rest}`}</span> : null}
        </div>
      ) : null}
      <p className="meta">{t(state.state === "ok" ? "integrations.cloudflare_on" : "integrations.cloudflare_how")}</p>
    </ServiceCard>
  );
}

/** Dış hizmetler: kart hizmetin, satır sunucunun. Bildirim düğmeleri komutu konsola yazar. */
export function IntegrationsScreen({ profiles, cards, onRefresh, revision, prepare, onGitHub, onLogin }: Props) {
  const t = useT();
  const github = useFleetGitHub(profiles, String(revision));
  const gitlab = useFleetGitLab(profiles, String(revision));
  const cloudflare = useManagementQuery(useMemo(() => () => bridge.cloudflare(), [revision]));
  return (
    <div className="screen" data-testid="screen-integrations">
      <PageHead icon="puzzle" title={t("nav.integrations")} note={t("integrations.subtitle")}>
        <div className="head-actions">
          <RefreshButton disabled={github.loading || gitlab.loading} onClick={() => { onRefresh(); void github.reload(); void gitlab.reload(); void cloudflare.reload(); }} testId="integrations-refresh" />
        </div>
      </PageHead>
      {profiles.length === 0 ? <p className="meta">{t("settings.no_servers")}</p> : (
        <div className="integrations">
          <GitHubCard rows={github.data} loading={github.loading} profiles={profiles} onGitHub={onGitHub} onLogin={onLogin} />
          <GitLabCard rows={gitlab.data} loading={gitlab.loading} profiles={profiles} prepare={prepare} onLogin={onLogin} />
          <CloudflareCard state={cloudflare.data} error={cloudflare.error} server={profiles[0]!.name} prepare={prepare} />
          {CHANNELS.map((channel) => <ChannelCard key={channel} channel={channel} cards={cards} prepare={prepare} onLogin={onLogin} />)}
        </div>
      )}
      <p className="meta">{t("integrations.keys_note")}</p>
    </div>
  );
}
