import { useRailwayServices } from "../hooks/useRailwayServices.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import { cardNote, cardSite } from "../lib/railway.ts";
import { PlatformCard } from "./PlatformCard.tsx";

export function RailwayCard({ onOpen }: { onOpen: () => void }) {
  const t = useT();
  const { data, error } = useRailwayServices();
  const note = cardNote(data, error);
  return <PlatformCard platform="railway" sites={data?.services.map(cardSite) ?? []} note={"names" in note ? note.names : t(note.key)}
    footer={data ? t(data.incomplete ? "rw.partial" : "rw.count", { count: data.services.length }) : "—"} onOpen={onOpen} />;
}
