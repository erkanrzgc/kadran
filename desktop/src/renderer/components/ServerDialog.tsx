import { useEffect, useRef, useState, type FormEvent } from "react";

import type { Profile } from "../bridge.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import type { Installed } from "../hooks/usePlatforms.ts";
import { PLATFORM_KEYS, PLATFORMS, PROVIDERS, isPlatform, type Platform } from "../lib/providers.ts";
import { PlatformSetup } from "./PlatformSetup.tsx";

/** Seçim kutusunun "başka" değeri; kaydedilmez. */
const OTHER = "__other__";
/** Go tarafındaki sınırla aynı (guard.MaxProvider). */
const MAX_PROVIDER = 64;

export interface ServerDraft {
  target: string;
  name: string;
  provider: string;
}

interface Props {
  /** Düzenlenen sunucu; yoksa yeni sunucu eklenir. */
  profile: Profile | null;
  pending: boolean;
  /** Eklenemedi: sebep kutunun içinde görünür. */
  error: string | null;
  onSubmit: (draft: ServerDraft) => void;
  onClose: () => void;
  installed: Installed;
  onCheckPlatforms: () => Promise<void>;
  onPlatform: (platform: Platform) => void;
}

/** "Sunucu ekle" ve kart ayarları. Yeni sunucuya önce bağlanılır, sonra kaydedilir. */
export function ServerDialog({ profile, pending, error, onSubmit, onClose, installed, onCheckPlatforms, onPlatform }: Props) {
  const t = useT();
  const dialog = useRef<HTMLDialogElement>(null);
  const [target, setTarget] = useState(profile?.target ?? "");
  const [name, setName] = useState(profile?.name ?? "");
  const [provider, setProvider] = useState(profile?.provider ?? "");
  // Listede olmayan etiket (elle yazılmış ya da dosyadan gelen) metin kutusunda düzenlenir.
  const [custom, setCustom] = useState(provider !== "" && !PROVIDERS.has(provider));

  useEffect(() => {
    const el = dialog.current;
    el?.showModal();
    // autoFocus değil: alan platformdan dönünce yeniden kurulur, odağı seçim kutusundan almamalı.
    el?.querySelector<HTMLInputElement>('[data-testid="target-input"]')?.focus();
    return () => el?.close();
  }, []);

  const value = target.trim();
  // Yalnız eklerken: kayıtlı bir sunucu platforma dönüşmez.
  const platform = profile === null && !custom && isPlatform(provider) ? provider : null;
  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (pending || platform || !value) return;
    onSubmit({ target: value, name: name.trim() || value, provider: provider.trim() });
  };
  const pickProvider = (key: string) => {
    setCustom(key === OTHER);
    setProvider(key === OTHER ? "" : key);
  };

  return (
    <dialog ref={dialog} className="operation-dialog" aria-labelledby="server-dialog-title" onCancel={(event) => { event.preventDefault(); if (!pending) onClose(); }} data-testid="server-dialog">
      <form onSubmit={submit}>
        <h2 id="server-dialog-title" className="title">{profile ? t("fleet.edit_title") : t("fleet.add_title")}</h2>
        {platform ? null : <p className="meta">{profile ? t("fleet.edit_body") : t("rail.hint")}</p>}
        <label className="form-field">{t("fleet.provider")}
          <select className="sel" value={custom ? OTHER : provider} disabled={pending} onChange={(e) => pickProvider(e.target.value)} data-testid="server-provider">
            <option value="">{t("fleet.no_provider")}</option>
            <optgroup label={t("platform.servers")}>
              {[...PROVIDERS].map(([key, view]) => <option value={key} key={key}>{view.name}</option>)}
              <option value={OTHER}>{t("fleet.other_provider")}</option>
            </optgroup>
            {profile ? null : (
              <optgroup label={t("platform.platforms")}>
                {PLATFORM_KEYS.map((key) => <option value={key} key={key}>{PLATFORMS[key].name}</option>)}
              </optgroup>
            )}
          </select>
        </label>
        {custom ? (
          <label className="form-field">{t("fleet.provider_name")}
            <input className="field" value={provider} disabled={pending} onChange={(e) => setProvider(e.target.value)} maxLength={MAX_PROVIDER} spellCheck={false} autoComplete="off" data-testid="server-provider-name" />
          </label>
        ) : null}
        {platform ? <PlatformSetup key={platform} platform={platform} installed={installed[platform] === true} onCheck={onCheckPlatforms} onOpen={() => onPlatform(platform)} onClose={onClose} /> : <>
        {profile ? null : (
          <label className="form-field">{t("rail.target_label")}
            <input className="field mono" value={target} disabled={pending} onChange={(e) => setTarget(e.target.value)} placeholder={t("rail.target_placeholder")} spellCheck={false} autoComplete="off" data-testid="target-input" />
          </label>
        )}
        <label className="form-field">{t("fleet.name")}
          <input className="field" value={name} disabled={pending} onChange={(e) => setName(e.target.value)} placeholder={value} spellCheck={false} autoComplete="off" data-testid="server-name" />
        </label>
        {profile ? null : <p className="scope-note">{t("setup.compact_help")}</p>}
        {error ? <p className="dialog-error" role="alert" data-testid="server-error">{error}</p> : null}
        <div className="form-actions">
          <button className="btn btn-ghost" type="button" disabled={pending} onClick={onClose} data-testid="server-cancel">{t("action.cancel")}</button>
          <button className="btn btn-primary" type="submit" disabled={pending || !value} data-testid="connect">{pending ? t("rail.connecting") : profile ? t("fleet.save") : t("rail.connect")}</button>
        </div>
        </>}
      </form>
    </dialog>
  );
}
