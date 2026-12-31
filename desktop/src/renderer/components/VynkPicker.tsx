import { useEffect, useState } from "react";

import { bridge, type VynkEntry } from "../bridge.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import type { VynkPick } from "../lib/management.ts";
import { vynkErrorText } from "../lib/vynk.ts";
import { LineIcon } from "./LineIcon.tsx";

const entryLabel = ({ title, app, server }: VynkEntry): string => [title, app, server].filter(Boolean).join(" · ");

/**
 * Ortam değişkenlerini Vynk'ten seçer (K-207). Burada yalnız adlar durur;
 * değerler onaydan sonra Go tarafında okunur ve arayüze hiç gelmez.
 */
export function VynkPicker({ value, disabled, onChange }: { value: VynkPick | null; disabled: boolean; onChange: (value: VynkPick | null) => void }) {
  const t = useT();
  const [installed, setInstalled] = useState(false);
  const [entries, setEntries] = useState<readonly VynkEntry[] | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    let alive = true;
    bridge.vynkInstalled().then((yes) => { if (alive) setInstalled(yes); }, () => {});
    return () => { alive = false; };
  }, []);
  if (!installed) return null;

  const select = (entry: VynkEntry | undefined) => onChange(entry ? { id: entry.id, keys: entry.fields } : null);
  const open = async () => {
    setLoading(true);
    setError(null);
    try {
      const list = await bridge.vynkEnvRecords();
      setEntries(list);
      select(list[0]);
    } catch (err) {
      setError(vynkErrorText(t, err));
    }
    setLoading(false);
  };
  const close = () => { setEntries(null); onChange(null); };
  const chosen = entries?.find((entry) => entry.id === value?.id);
  const toggle = (name: string, on: boolean) => {
    if (chosen && value) onChange({ id: chosen.id, keys: chosen.fields.filter((field) => (field === name ? on : value.keys.includes(field))) });
  };

  if (entries === null) {
    return (
      <div className="vynk-pick">
        <button type="button" className="btn btn-ghost" disabled={disabled || loading} onClick={() => void open()} data-testid="vynk-open"><LineIcon name="lock" />{t("vynk.take")}</button>
        {error ? <p className="operation-message is-bad" role="alert" data-testid="vynk-error">{error}</p> : null}
      </div>
    );
  }
  return (
    <fieldset className="vynk-pick is-open" disabled={disabled} data-testid="vynk-pick">
      <legend>{t("vynk.from")}</legend>
      {chosen && value ? <>
        <select className="sel" aria-label={t("vynk.record")} value={chosen.id} onChange={(event) => select(entries.find((entry) => entry.id === event.target.value))} data-testid="vynk-record">
          {entries.map((entry) => <option key={entry.id} value={entry.id}>{entryLabel(entry)}</option>)}
        </select>
        <div className="vynk-keys">
          {chosen.fields.map((name) => <label key={name}><input type="checkbox" checked={value.keys.includes(name)} onChange={(event) => toggle(name, event.target.checked)} data-testid={`vynk-key-${name}`} /><span className="mono">{name}</span></label>)}
        </div>
        <p className="hint" data-testid="vynk-count">{t("vynk.count", { count: value.keys.length })} {t("vynk.take_hint")}</p>
      </> : <p className="hint" data-testid="vynk-empty">{t("vynk.empty")}</p>}
      <button type="button" className="btn btn-ghost" onClick={close} data-testid="vynk-close"><LineIcon name="close" />{t("vynk.take_none")}</button>
    </fieldset>
  );
}
