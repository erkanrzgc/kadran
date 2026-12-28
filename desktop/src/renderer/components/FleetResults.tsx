import type { ReactNode } from "react";

import { useT } from "../i18n/I18nProvider.tsx";
import { listState, type Coverage, type UnreadServer } from "../lib/fleet.ts";
import { LineIcon, type LineIconName } from "./LineIcon.tsx";

interface Props extends Coverage {
  rows: number;
  id: string;
  icon: LineIconName;
  empty: string;
  onLogin?: (name: string) => void;
  onServers?: () => void;
  children: ReactNode;
}

const namesOf = (servers: readonly UnreadServer[]): string => servers.map((s) => s.name).join(", ");

/** Giriş isteyen her sunucuya bir düğme: konsolda `login` satırını hazırlar, çalıştırmaz. */
function LoginButtons({ servers, onLogin }: { servers: readonly UnreadServer[]; onLogin: (name: string) => void }) {
  const t = useT();
  return servers.map(({ target, name }) => (
    <button type="button" className="btn btn-ghost" key={target} data-testid={`login-${target}`} onClick={() => onLogin(name)}>
      <LineIcon name="lock" />
      {t("fleet.sign_in", { name })}
    </button>
  ));
}

/** Toplu liste: satır varsa tablo ve okunamayanların notu, yoksa nedeni ve düğmesi olan tek kart. */
export function FleetResults({ rows, loading, unread, id, icon, empty, onLogin = () => {}, onServers, children }: Props) {
  const t = useT();
  const state = listState(rows, loading, unread);
  const login = unread.filter((s) => s.reason === "totp");
  const failed = unread.filter((s) => s.reason === "unreachable");
  const noticeId = id === "fleet-audit" ? "ops-failed" : "fleet-unread";

  if (state === "table") {
    return (
      <>
        {unread.length > 0 ? (
          <div className="fleet-note" data-testid={noticeId}>
            {failed.length > 0 ? <span>{t("fleet.unread", { names: namesOf(failed) })}</span> : null}
            {login.length > 0 ? <span>{t("fleet.login_needed", { names: namesOf(login) })}</span> : null}
            <LoginButtons servers={login} onLogin={onLogin} />
          </div>
        ) : null}
        <section className="well is-flush">{children}</section>
      </>
    );
  }

  const title = { loading: "resource.loading", empty, totp: "fleet.login_title", unreachable: "fleet.unreachable_title" }[state];
  return (
    <div className="empty-card" role="status" data-testid={`${id}-empty`}>
      <span className="empty-icon" aria-hidden="true"><LineIcon name={icon} size={22} /></span>
      <p className="empty-title">{t(title)}</p>
      {state === "totp" || state === "unreachable" ? (
        <div data-testid={noticeId}>
          {login.length > 0 ? <p className="empty-body">{t("fleet.login_body", { names: namesOf(login) })}</p> : null}
          {failed.length > 0 ? <p className="empty-body">{t("fleet.unread", { names: namesOf(failed) })}</p> : null}
          <div className="empty-actions"><LoginButtons servers={login} onLogin={onLogin} /></div>
        </div>
      ) : null}
      {onServers && (state === "empty" || state === "unreachable") ? (
        <button type="button" className="btn btn-ghost" onClick={onServers} data-testid="fleet-view-servers"><LineIcon name="server" />{t("fleet.view_servers")}</button>
      ) : null}
    </div>
  );
}
