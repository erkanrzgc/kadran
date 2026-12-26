import { createSingleFlight } from "./single-flight.ts";

export const engines = ["db", "redis"] as const;
export type Engine = typeof engines[number];
export type Action = "backup" | "create" | "delete" | "upgrade" | "restore";
export type Prepare = (server: string, line: string) => void;
export interface Backup { name: string; size: string }
export interface Database {
  state: "absent" | "unsupported" | "failed" | "running" | "stopped" | "creating" | "deleting";
  memory: string;
  last?: Backup;
}
export type DatabaseApp = { id: string } & Record<Engine, Database>;
export type AppRow = DatabaseApp & { server: string; target: string };
export const validID = (id: string) => /^[a-z][a-z0-9-]{0,31}$/.test(id);

export function backupDate(name: string) {
  const date = new Date(name.replace(/^(\d{4})(\d\d)(\d\d)T(\d\d)(\d\d)(\d\d)Z$/, "$1-$2-$3T$4:$5:$6Z"));
  if (!Number.isFinite(date.valueOf()) || date.toISOString().replace(/[-:]|\.000/g, "") !== name) throw new Error("invalid backup");
  return date;
}

export function databaseLine(engine: Engine, action: Action, id: string, name = "") {
  if (!validID(id) || !engines.includes(engine)) throw new Error("invalid database");
  if (action === "restore") backupDate(name);
  return [engine, action, id, ...(action === "restore" ? [name] : [])].join(" ");
}

// Aynı ekranda tek okuma paylaşılır. Yeni ekran veya komut önceki
// okumayı bekler ama sonucunu kullanmaz.
export function databaseReader<T>(load: (target: string) => Promise<T>) {
  const pending = new Map<string, Promise<T>>();
  return () => {
    const flight = createSingleFlight<T>();
    return (target: string) => flight(target, () => {
      const start = () => load(target);
      const previous = pending.get(target);
      const job = (previous ? previous.then(start, start) : start()).finally(() => {
        if (pending.get(target) === job) pending.delete(target);
      });
      pending.set(target, job);
      return job;
    });
  };
}
