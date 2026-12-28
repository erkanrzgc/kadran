import { createContext, useContext } from "react";

import type { Inventory } from "./useApplications.ts";

export const InventoryContext = createContext<Inventory | null>(null);

/** Bütün sayfaların ortak uygulama bilgisi. */
export function useInventory(): Inventory {
  const inventory = useContext(InventoryContext);
  if (!inventory) throw new Error("useInventory needs the App's InventoryContext");
  return inventory;
}
