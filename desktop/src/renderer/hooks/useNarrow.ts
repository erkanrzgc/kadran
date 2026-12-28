import { useEffect, useState } from "react";

/** Pencere yan yana iki sütuna dar mı? */
export function useNarrow() {
  const [media] = useState(() => window.matchMedia("(width < 1050px)"));
  const [narrow, setNarrow] = useState(media.matches);
  useEffect(() => {
    const sync = () => setNarrow(media.matches);
    media.addEventListener("change", sync);
    return () => media.removeEventListener("change", sync);
  }, [media]);
  return narrow;
}
