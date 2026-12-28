import { useState } from "react";

import { bridge } from "../bridge.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import { LineIcon } from "./LineIcon.tsx";

/** Kullanıcının kendi terminalinde çalıştıracağı komut; Kadran çalıştırmaz, yalnız kopyalar. */
export function CommandLine({ command }: { command: string }) {
  const t = useT();
  const [label, setLabel] = useState("github.copy");
  const copy = () => bridge.copyText(command).then(() => setLabel("vc.copied"), () => setLabel("vc.copyError"));
  const space = command.indexOf(" ");
  return <span className="command-line"><code><b>{command.slice(0, space)}</b>{command.slice(space)}</code><button type="button" className="btn btn-ghost" onClick={copy} data-testid="command-copy"><LineIcon name="copy" />{t(label)}</button></span>;
}
