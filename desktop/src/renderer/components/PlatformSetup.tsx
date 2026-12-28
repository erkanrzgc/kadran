import { useState } from "react";

import { useT } from "../i18n/I18nProvider.tsx";
import { PLATFORMS, type Platform } from "../lib/providers.ts";
import { CommandLine } from "./CommandLine.tsx";
import { LineIcon } from "./LineIcon.tsx";

interface Props {
  platform: Platform;
  installed: boolean;
  onCheck: () => Promise<void>;
  onOpen: () => void;
  onClose: () => void;
}

/** "Add" penceresinde platform seçilince: SSH alanları yerine nasıl bağlanacağı. */
export function PlatformSetup({ platform, installed, onCheck, onOpen, onClose }: Props) {
  const t = useT();
  const [checked, setChecked] = useState(false);
  const { name, install, login } = PLATFORMS[platform];
  return <div data-testid={`setup-${platform}`}>
    <p className="meta">{t("platform.intro", { name })}</p>
    <ol className="platform-steps">
      {installed ? null : <li><span>{t("platform.install")}</span><CommandLine command={install} /></li>}
      <li><span>{t("platform.login")}</span><CommandLine command={login} /></li>
    </ol>
    {!installed && checked ? <p className="dialog-error" role="alert">{t("platform.missing", { name })}</p> : null}
    <div className="form-actions">
      <button className="btn btn-ghost" type="button" onClick={onClose} data-testid="platform-cancel">{t("action.cancel")}</button>
      {installed ? <button className="btn btn-primary" type="button" onClick={onOpen} data-testid="platform-open"><LineIcon name="external" />{t("platform.open", { name })}</button>
        : <button className="btn btn-primary" type="button" onClick={() => void onCheck().then(() => setChecked(true))} data-testid="platform-check"><LineIcon name="refresh" />{t("platform.check")}</button>}
    </div>
  </div>;
}
