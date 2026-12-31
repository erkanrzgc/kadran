import { useState } from "react";

import { bridge, type Profile } from "../bridge.ts";
import { FixList } from "../components/FixList.tsx";
import { LineIcon } from "../components/LineIcon.tsx";
import { PageHead } from "../components/PageHead.tsx";
import { Panel } from "../components/Panel.tsx";
import { ProblemCheck } from "../components/ProblemCheck.tsx";
import { useT } from "../i18n/I18nProvider.tsx";
import { errorText } from "../lib/errors.ts";
import { CONTACT, GUIDES, SHORTCUTS, type HelpTopic } from "../lib/help.ts";
import type { VersionPayload } from "../lib/types.ts";
import { useToast } from "../toast/ToastProvider.tsx";

function Topics({ topics }: { topics: readonly HelpTopic[] }) {
  const t = useT();
  const toast = useToast();
  const open = (topic: string) => void bridge.openHelp(topic).catch((err: unknown) => toast("toast.github_open_failed", { error: errorText(err) }));
  return topics.map(({ topic, icon }) => (
    <button type="button" className="help-row" key={topic} onClick={() => open(topic)} data-testid={`help-open-${topic}`}>
      <span className="help-icon"><LineIcon name={icon} size={16} /></span>
      <span className="set-label"><strong>{t(`help.topic.${topic}`)}</strong><span>{t(`help.about.${topic}`)}</span></span>
      <LineIcon name="external" />
    </button>
  ));
}

/** Çözümler, denetim, rehberler ve kısayollar. Bağlantılar tarayıcıda, GitHub'da açılır. */
export function HelpScreen({ profiles, version }: { profiles: readonly Profile[]; version: VersionPayload | null }) {
  const t = useT();
  const [search, setSearch] = useState("");
  const [open, setOpen] = useState<string | null>(null);
  const showFix = (id: string) => {
    setSearch("");
    setOpen(id);
    requestAnimationFrame(() => {
      const head = document.querySelector<HTMLElement>(`[data-testid="fix-toggle-${id}"]`);
      head?.scrollIntoView({ block: "center" });
      head?.focus();
    });
  };
  return (
    <div className="screen" data-testid="screen-help">
      <PageHead icon="help" title={t("nav.help")} note={t("help.subtitle")} />
      <div className="help">
        <div className="help-side">
          <FixList search={search} onSearch={setSearch} open={open} onOpen={setOpen} />
          <Panel icon="book" title={t("help.guides")} flush><Topics topics={GUIDES} /></Panel>
        </div>
        <div className="help-side">
          <ProblemCheck profiles={profiles} version={version} onFix={showFix} />
          <Panel icon="help" title={t("help.contact")} flush><Topics topics={CONTACT} /></Panel>
          <Panel icon="keyboard" title={t("help.shortcuts")} flush>
            <dl className="help-keys">
              {SHORTCUTS.map(({ key, keys, console: inConsole }) => (
                <div key={key}>
                  <dt>{t(`help.key.${key}`)}{inConsole ? <span>{t("help.in_console")}</span> : null}</dt>
                  <dd>{keys.map((name) => <kbd key={name}>{name}</kbd>)}</dd>
                </div>
              ))}
            </dl>
          </Panel>
        </div>
      </div>
    </div>
  );
}
