import { useState } from "react";

import { useAppearance } from "../../appearance/AppearanceProvider.tsx";
import { bridge, type ImportPreview, type Profile } from "../../bridge.ts";
import { useT } from "../../i18n/I18nProvider.tsx";
import { errorText } from "../../lib/errors.ts";
import { useToast } from "../../toast/ToastProvider.tsx";
import { LineIcon } from "../LineIcon.tsx";
import { Panel } from "../Panel.tsx";
import { SetRow } from "../SetRow.tsx";

/** Dosyanın yapacağı değişiklik; kullanıcı onaylamadan hiçbir şey yazılmaz. */
function Preview({ preview, busy, onApply, onCancel }: { preview: ImportPreview; busy: boolean; onApply: (look: boolean) => void; onCancel: () => void }) {
  const t = useT();
  const [look, setLook] = useState(preview.appearance);
  const nothing = preview.added.length === 0 && !look;
  return (
    <div className="transfer-preview" data-testid="transfer-preview">
      {preview.added.map((p) => <div className="set-line" key={p.target}><LineIcon name="plus" /><div className="set-label"><strong>{p.name}</strong><span className="mono">{p.target}</span></div></div>)}
      {preview.added.length === 0 ? <p className="meta">{t("transfer.no_new")}</p> : null}
      {preview.known > 0 ? <p className="meta">{t("transfer.known", { count: preview.known })}</p> : null}
      {preview.skipped.map((s) => <p className="meta is-warn" key={s.target}>{t("transfer.skipped", { target: s.target, reason: s.reason })}</p>)}
      {preview.appearance ? <label className="transfer-look"><input type="checkbox" checked={look} onChange={(event) => setLook(event.target.checked)} data-testid="transfer-look" />{t("transfer.look")}</label> : null}
      <div className="transfer-actions">
        <button type="button" className="btn btn-primary" disabled={busy || nothing} onClick={() => onApply(look)} data-testid="transfer-apply"><LineIcon name="check" />{t("transfer.apply")}</button>
        <button type="button" className="btn btn-ghost" disabled={busy} onClick={onCancel} data-testid="transfer-cancel">{t("transfer.cancel")}</button>
      </div>
    </div>
  );
}

/** Sunucu listesi ve görünümü başka bir bilgisayara taşır (K-223). Dosyada anahtar, kod ya da oturum yoktur. */
export function TransferSettings({ onServers }: { onServers: (profiles: Profile[]) => void }) {
  const t = useT();
  const toast = useToast();
  const { update } = useAppearance();
  const [busy, setBusy] = useState(false);
  const [preview, setPreview] = useState<ImportPreview | null>(null);
  const run = async (work: () => Promise<void>) => {
    setBusy(true);
    try {
      await work();
    } catch (err) {
      toast("transfer.failed", { error: errorText(err) });
    } finally {
      setBusy(false);
    }
  };
  const save = () => run(async () => { if (await bridge.exportSettings()) toast("transfer.saved"); });
  const read = () => run(async () => {
    setPreview(null);
    const next = await bridge.readSettingsFile();
    if (!next.cancelled) setPreview(next);
  });
  const apply = (look: boolean) => run(async () => {
    const { servers, appearance } = await bridge.importSettings(look);
    onServers(servers);
    if (appearance) update(appearance);
    setPreview(null);
    toast("transfer.done");
  });
  return (
    <Panel icon="archive" title={t("transfer.title")}>
      <SetRow title={t("transfer.export")} hint={t("transfer.export_hint")}>
        <button type="button" className="btn btn-ghost" disabled={busy} onClick={() => void save()} data-testid="transfer-export"><LineIcon name="archive" />{t("transfer.export_action")}</button>
      </SetRow>
      <SetRow title={t("transfer.import")} hint={t("transfer.import_hint")}>
        <button type="button" className="btn btn-ghost" disabled={busy} onClick={() => void read()} data-testid="transfer-import"><LineIcon name="plus" />{t("transfer.import_action")}</button>
      </SetRow>
      {preview ? <Preview preview={preview} busy={busy} onApply={(look) => void apply(look)} onCancel={() => setPreview(null)} /> : null}
    </Panel>
  );
}
