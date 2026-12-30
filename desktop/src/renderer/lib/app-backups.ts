import { backupDate, validID, type Backup } from "./databases.ts";

export const BACKUP_KINDS = ["manual", "daily", "before-restore"] as const;

/** Uygulamanın disklerinin tek andaki kopyası (K-197). */
export interface AppBackup extends Backup { kind: string; postgres: boolean; redis: boolean }
export interface AppBackupRow { id: string; daily: boolean; state: "read" | "failed"; backups: AppBackup[] }
/** `supported` false ise sunucu bu özelliği tanımıyor; "yedek yok" demek değildir. */
export interface AppBackups { supported: boolean; apps: AppBackupRow[] }

const checked = (id: string) => {
  if (!validID(id)) throw new Error("invalid app");
  return id;
};

export const backupLine = (id: string) => `app backup ${checked(id)}`;
export const nightlyLine = (id: string, on: boolean) => `app update -daily-backup${on ? "" : "=false"} ${checked(id)}`;
export function restoreLine(id: string, name: string): string {
  backupDate(name);
  return `app restore ${checked(id)} ${name}`;
}
