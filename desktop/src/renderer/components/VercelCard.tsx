import { useVercelProjects } from "../hooks/useVercelProjects.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import { cardNote, cardSite } from "../lib/vercel.ts";
import { PlatformCard } from "./PlatformCard.tsx";

export function VercelCard({ onOpen }: { onOpen: () => void }) {
  const t = useT();
  const { data, error } = useVercelProjects();
  const note = cardNote(data, error);
  return <PlatformCard platform="vercel" sites={data?.projects.map(cardSite) ?? []} note={"names" in note ? note.names : t(note.key)}
    footer={data ? t(data.incomplete ? "vc.partial" : "vc.count", { count: data.projects.length }) : "—"} onOpen={onOpen} />;
}
