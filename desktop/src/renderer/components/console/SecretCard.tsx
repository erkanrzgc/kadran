import { useEffect, useState } from "react";

import { bridge } from "../../bridge.ts";
import { useT } from "../../i18n/I18nProvider.tsx";
import { vynkErrorText } from "../../lib/vynk.ts";
import { LineIcon } from "../LineIcon.tsx";

interface Props {
  /** Kart içeriği; kapalıyken null: o zaman hiçbir şey çizilmez, metin DOM'da kalmaz. */
  content: string | null;
  /** İçeriğin bir daha okunamayacak kısmı; yoksa null. */
  kept: string | null;
  /** Kartı üreten çalışma; Vynk'e kaydederken değerin yerine bu gider. */
  run: string | null;
  onClose: () => void;
  /** Panelin üstünde kalan yer (px): kart pencerenin üstüne taşmasın, gövdesi kayar. */
  maxHeight: number;
}

type Save = { state: "idle" | "waiting" | "saved" } | { state: "failed"; error: string };

/**
 * Gizli çıktı kartı: TOTP kurulumu, üretilen parolalar, kurtarma kodları.
 * Metin olduğu gibi ve eş aralıklı gösterilir; hiçbir yere yazılmaz
 * (lib/consoleSession.ts). TOTP kurulumunun QR'ı ve sırrı seçilemez; bir daha
 * okunamayan değerler elle saklanabilsin diye seçilip kopyalanabilir.
 */
export function SecretCard({ content, kept, run, onClose, maxHeight }: Props) {
  const t = useT();
  const [vynk, setVynk] = useState(false);
  const [save, setSave] = useState<Save>({ state: "idle" });
  const open = kept !== null;
  useEffect(() => {
    if (!open) return;
    let alive = true;
    bridge.vynkInstalled().then((yes) => { if (alive) setVynk(yes); }, () => {});
    return () => { alive = false; };
  }, [open]);
  if (content === null) return null;
  const copyable = content === kept;
  const block = copyable ? undefined : (e: { preventDefault: () => void }) => e.preventDefault();
  const saveToVynk = () => {
    if (run === null) return;
    setSave({ state: "waiting" });
    bridge.vynkSaveSecret(run).then(
      () => setSave({ state: "saved" }),
      (err: unknown) => setSave({ state: "failed", error: vynkErrorText(t, err) }),
    );
  };
  const note = save.state === "waiting" ? t("vynk.waiting") : save.state === "saved" ? t("vynk.saved") : save.state === "failed" ? save.error : null;
  return (
    <section className="console-card" role="dialog" aria-label={t("console.card_title")} data-testid="console-card" style={{ maxHeight }}>
      <header className="console-card-head">
        <strong>{t("console.card_title")}</strong>
        <span>{t(kept === null ? "console.card_hint" : "console.card_keep_hint")}</span>
      </header>
      <pre className="console-card-body" data-kept={copyable} data-testid="console-card-body" onCopy={block} onContextMenu={block}>
        {content}
      </pre>
      <div className="console-card-foot">
        {note === null ? null : <p role="status" data-level={save.state === "failed" ? "bad" : undefined} data-testid="console-card-note">{note}</p>}
        {vynk && kept !== null && save.state !== "saved" ? (
          <button type="button" className="btn btn-ghost" disabled={save.state === "waiting"} onClick={saveToVynk} data-testid="console-card-vynk">
            <LineIcon name="lock" />
            {t("vynk.save")}
          </button>
        ) : null}
        <button type="button" className="btn btn-primary" onClick={onClose} data-testid="console-card-saved">
          <LineIcon name="check" />
          {t("console.card_saved")}
        </button>
      </div>
    </section>
  );
}
