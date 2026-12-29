import { bridge } from "../bridge.ts";
import { LineIcon } from "../components/LineIcon.tsx";
import { PageHead } from "../components/PageHead.tsx";
import { Panel } from "../components/Panel.tsx";
import { useT } from "../i18n/I18nProvider.tsx";
import { errorText } from "../lib/errors.ts";
import { CONTACT, GUIDES, SHORTCUTS, type HelpTopic } from "../lib/help.ts";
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

/** Rehberler, kısayollar ve iletişim. Bağlantılar tarayıcıda, GitHub'da açılır. */
export function HelpScreen() {
  const t = useT();
  return (
    <div className="screen" data-testid="screen-help">
      <PageHead icon="help" title={t("nav.help")} note={t("help.subtitle")} />
      <div className="help">
        <Panel icon="book" title={t("help.guides")} flush><Topics topics={GUIDES} /></Panel>
        <div className="help-side">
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
          <Panel icon="help" title={t("help.contact")} flush><Topics topics={CONTACT} /></Panel>
        </div>
      </div>
    </div>
  );
}
