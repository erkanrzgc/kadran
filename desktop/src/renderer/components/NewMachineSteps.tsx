import { useT } from "../i18n/I18nProvider.tsx";
import type { NewMachine } from "../lib/connect.ts";
import { CommandLine } from "./CommandLine.tsx";

const GET_CLI = "irm https://raw.githubusercontent.com/erkanrzgc/kadran/main/scripts/get-kadran.ps1 | iex";

/** Yeni sunucunun adımları. Komutları kullanıcı kendi terminalinde çalıştırır; Kadran çalıştırmaz ve bitmesini beklemez. */
export function NewMachineSteps({ machine, typed }: { machine: NewMachine | null; typed: boolean }) {
  const t = useT();
  return (
    <ol className="connect-steps" data-testid="connect-steps">
      <li><strong>{t("connect.tool")}</strong><CommandLine command={GET_CLI} /></li>
      <li>
        <strong>{t("connect.install")}</strong>
        {machine ? <CommandLine command={machine.install} /> : <p className="connect-wait" data-testid="connect-wait">{t(typed ? "connect.invalid" : "connect.waiting")}</p>}
        {machine && machine.admin !== "root" ? <p className="scope-note" data-testid="connect-sudo">{t("connect.sudo", { user: machine.admin })}</p> : null}
        <p className="scope-note">{t("connect.needs")}</p>
      </li>
      <li><strong>{t("connect.finish")}</strong></li>
    </ol>
  );
}
