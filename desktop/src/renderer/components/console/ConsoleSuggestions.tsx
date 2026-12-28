import { useT } from "../../i18n/I18nProvider.tsx";

const TAB_KEY = "Tab";

interface Props {
  words: readonly string[];
  onChoose: (word: string) => void;
}

/** Yazılan satırın adayları. Tab satırda tamamlar; düğmeler fare içindir, sekme sırasına girmez. */
export function ConsoleSuggestions({ words, onChoose }: Props) {
  const t = useT();
  if (words.length === 0) return null;
  return (
    <div className="console-suggest" role="group" aria-label={t("console.suggestions")} data-testid="console-suggestions">
      {words.map((word) => <button key={word} type="button" tabIndex={-1} className="console-chip" onClick={() => onChoose(word)} data-testid="console-suggestion">{word}</button>)}
      <span className="console-tab" aria-hidden="true">{TAB_KEY}</span>
    </div>
  );
}
