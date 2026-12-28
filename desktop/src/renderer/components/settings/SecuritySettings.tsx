import { useCallback, useEffect, useState } from "react";

import { bridge, type Profile } from "../../bridge.ts";
import { useInventory } from "../../hooks/useInventory.ts";
import { useManagementQuery } from "../../hooks/useManagementQuery.ts";
import { useT } from "../../i18n/I18nProvider.tsx";
import { errorText } from "../../lib/errors.ts";
import { classifyFailure } from "../../lib/fleet.ts";
import { providerView } from "../../lib/providers.ts";
import { useToast } from "../../toast/ToastProvider.tsx";
import { BrandTile } from "../BrandTile.tsx";
import { Segmented } from "../Segmented.tsx";
import { SetRow } from "../SetRow.tsx";
import { LineIcon } from "../LineIcon.tsx";

interface Props {
  profiles: readonly Profile[];
  onOpen: (target: string) => void;
  onLogin: (name: string) => void;
}

/** Sunucunun kod sorma aralığı. Değiştirmek Status sayfasındaki karttan: onay ve kod konsolda. */
function SignInLine({ profile, onOpen, onLogin }: { profile: Profile } & Omit<Props, "profiles">) {
  const t = useT();
  const load = useCallback(() => bridge.signIn(profile.target), [profile.target]);
  const { data, error, loading } = useManagementQuery(load);
  const locked = error !== null && classifyFailure(error) === "totp";
  const view = providerView(profile.provider ?? "");
  const state = loading ? "resource.loading" : data ? `signin.${data.policy}` : locked ? "fleet.totp_required" : "fleet.unreachable";
  return (
    <div className="set-line" data-testid={`security-${profile.target}`}>
      <BrandTile icon={view.icon} color={view.color} ink={view.ink} size="sm" />
      <div className="set-label"><strong>{profile.name}</strong><span>{t(state)}</span></div>
      {locked ? (
        <button type="button" className="btn btn-ghost" onClick={() => onLogin(profile.name)} data-testid={`security-login-${profile.target}`}><LineIcon name="lock" />{t("fleet.sign_in", { name: profile.name })}</button>
      ) : (
        <button type="button" className="btn btn-ghost" disabled={!data} onClick={() => onOpen(profile.target)} data-testid={`security-change-${profile.target}`}><LineIcon name="clock" />{t("security.change")}</button>
      )}
    </div>
  );
}

/** Girişsizken görünen son listenin saklanması (K-179). Değeri Go döndürür. */
function StoredList() {
  const t = useT();
  const toast = useToast();
  const { forget } = useInventory();
  const [on, setOn] = useState<boolean | null>(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    let current = true;
    bridge.fleetEnabled().then((value) => { if (current) setOn(value); }, (err: unknown) => toast("toast.save_failed", { error: errorText(err) }));
    return () => { current = false; };
  }, [toast]);
  const run = async (work: () => Promise<void>, done: string, clears: boolean) => {
    setBusy(true);
    try {
      await work();
      if (clears) forget();
      toast(done);
    } catch (err) {
      toast("toast.save_failed", { error: errorText(err) });
    } finally {
      setOn(await bridge.fleetEnabled().catch(() => null));
      setBusy(false);
    }
  };
  return (
    <div className="set-card">
      <SetRow title={t("security.stored")} hint={t("security.stored_hint")}>
        <Segmented
          label={t("security.stored")}
          value={on === false ? "off" : "on"}
          options={[{ value: "on", label: t("settings.console_on"), testId: "stored-on" }, { value: "off", label: t("settings.console_off"), testId: "stored-off" }]}
          disabled={on === null || busy}
          onChange={(next) => void run(() => bridge.setFleetEnabled(next === "on"), next === "on" ? "security.stored_on" : "security.stored_off", next === "off")}
        />
      </SetRow>
      <SetRow title={t("security.clear")} hint={t("security.clear_hint")}>
        <button type="button" className="btn btn-ghost" disabled={busy || on !== true} onClick={() => void run(bridge.clearFleet, "security.cleared", true)} data-testid="stored-clear"><LineIcon name="trash" />{t("security.clear_action")}</button>
      </SetRow>
    </div>
  );
}

export function SecuritySettings({ profiles, onOpen, onLogin }: Props) {
  const t = useT();
  return (
    <>
      <section>
        <h2 className="section-title">{t("signin.title")}</h2>
        <div className="set-card">
          <p className="hint">{t("security.signin_hint")}</p>
          {profiles.length === 0 ? <span className="empty">{t("settings.no_servers")}</span> : profiles.map((p) => <SignInLine key={p.target} profile={p} onOpen={onOpen} onLogin={onLogin} />)}
        </div>
      </section>
      <section>
        <h2 className="section-title">{t("security.stored_title")}</h2>
        <StoredList />
      </section>
    </>
  );
}
