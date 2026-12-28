import type { ReactNode } from "react";

import type { Profile } from "../bridge.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import { LineIcon } from "./LineIcon.tsx";
import { ServerMenu } from "./ServerMenu.tsx";
import { WindowButtons } from "./WindowButtons.tsx";

interface Props {
  profiles: readonly Profile[];
  tabs: readonly string[];
  /** Sekmeler. */
  children: ReactNode;
  consoleOpen: boolean;
  onOpenServer: (target: string) => void;
  onConsole: () => void;
}

/**
 * Düz üst çubuk: sekmeler, konsol ve pencere düğmeleri. Sayfanın ya da sunucunun
 * adı burada tekrarlanmaz: ad sekmede, sağlık sunucu menüsünün başında.
 */
export function TopBar({ profiles, tabs, children, consoleOpen, onOpenServer, onConsole }: Props) {
  const t = useT();
  const label = `${t(consoleOpen ? "console.close" : "console.open")} (Ctrl+\`)`;
  return (
    <header className="topbar">
      {children}
      {tabs.length === 0 ? null : <ServerMenu profiles={profiles.filter((p) => !tabs.includes(p.target))} onOpen={onOpenServer} />}
      <div className="topbar-right">
        <button type="button" className={consoleOpen ? "bar-btn is-on" : "bar-btn"} title={label} aria-label={label} aria-pressed={consoleOpen} onClick={onConsole} data-testid="console-toggle">
          <LineIcon name="terminal" size={16} />
        </button>
        <WindowButtons />
      </div>
    </header>
  );
}
