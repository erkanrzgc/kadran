import { bridge } from "../bridge.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import { errorText } from "../lib/errors.ts";
import { searchFixes, stepKeys, type Fix } from "../lib/fixes.ts";
import { useToast } from "../toast/ToastProvider.tsx";
import { CommandLine } from "./CommandLine.tsx";
import { LineIcon } from "./LineIcon.tsx";
import { Panel } from "./Panel.tsx";

function Card({ fix, open, onToggle }: { fix: Fix; open: boolean; onToggle: () => void }) {
  const t = useT();
  const toast = useToast();
  const guide = (topic: string) => void bridge.openHelp(topic).catch((err: unknown) => toast("toast.github_open_failed", { error: errorText(err) }));
  return (
    <article className="fix" data-testid={`fix-${fix.id}`} data-open={open}>
      <button type="button" className="fix-head" aria-expanded={open} onClick={onToggle} data-testid={`fix-toggle-${fix.id}`}>
        <strong>{t(`fix.${fix.id}.see`)}</strong><LineIcon name="chevron" />
      </button>
      {open ? (
        <div className="fix-body">
          <p>{t(`fix.${fix.id}.why`)}</p>
          <ol>{stepKeys(fix).map((key) => <li key={key}>{t(key)}</li>)}</ol>
          {fix.command ? <CommandLine command={fix.command} /> : null}
          {fix.guide ? <button type="button" className="btn btn-ghost" onClick={() => guide(fix.guide!)} data-testid={`fix-guide-${fix.id}`}><LineIcon name="book" />{t("fix.guide")}</button> : null}
        </div>
      ) : null}
    </article>
  );
}

interface Props {
  search: string;
  onSearch: (text: string) => void;
  open: string | null;
  onOpen: (id: string | null) => void;
}

/** Ne görüyorsun → neden → ne yap. Hata metninden bir parça yazınca bulunur. */
export function FixList({ search, onSearch, open, onOpen }: Props) {
  const t = useT();
  const found = searchFixes(search, t);
  return (
    <Panel icon="idea" title={t("fix.title")} flush testId="fixes">
      <div className="fix-search list-search"><LineIcon name="search" /><input type="search" className="field" value={search} placeholder={t("fix.search")} aria-label={t("fix.search")} onChange={(event) => onSearch(event.target.value)} data-testid="fix-search" /></div>
      {found.map((fix) => <Card key={fix.id} fix={fix} open={open === fix.id} onToggle={() => onOpen(open === fix.id ? null : fix.id)} />)}
      {found.length === 0 ? <p className="empty" data-testid="fix-none">{t("fix.none")}</p> : null}
    </Panel>
  );
}
