import { createContext, useContext } from "react";

/** Açık sunucunun konsoluna bir komut yazar; çalıştırmaz. App sağlar. */
export const ConsoleCommandContext = createContext<(line: string) => void>(() => {});

export const useConsoleCommand = () => useContext(ConsoleCommandContext);
