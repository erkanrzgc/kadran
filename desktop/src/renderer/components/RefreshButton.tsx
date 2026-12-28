import type { Ref } from "react";

import { useT } from "../i18n/I18nProvider.tsx";
import { LineIcon } from "./LineIcon.tsx";

interface Props {
  onClick: () => void;
  testId: string;
  disabled?: boolean;
  ref?: Ref<HTMLButtonElement>;
}

export function RefreshButton({ onClick, testId, disabled = false, ref }: Props) {
  const t = useT();
  return <button type="button" className="btn btn-ghost" ref={ref} disabled={disabled} onClick={onClick} data-testid={testId}><LineIcon name="refresh" />{t("status.refresh")}</button>;
}
