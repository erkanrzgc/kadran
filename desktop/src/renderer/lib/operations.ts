export interface Notice {
  /** Hedefin tam adı; liste yenilenemese de sonuç kime ait belli olur. */
  label: string;
  /** Sonuç metninin anahtarı. */
  result: string;
}
export type OperationListener = (notice?: Notice, key?: string) => void;

/**
 * Bir platform sayfasının süren işlemleri. İşlem sayfadan bağımsızdır: sayfa kapansa da
 * sürer, sonucu açık ekran ya da sonra açılan ilk ekran gösterir.
 */
export class Operations {
  readonly pending = new Set<string>();
  readonly listeners = new Set<OperationListener>();
  private unread: Notice[] = [];

  /** `run`, sonuç metninin anahtarını döner; hata da anahtara çevrilmiş olmalı. */
  async start(key: string, label: string, run: () => Promise<string>): Promise<void> {
    if (this.pending.has(key)) return;
    this.pending.add(key);
    this.listeners.forEach((fn) => fn());
    const notice = { label, result: await run() };
    this.pending.delete(key);
    if (this.listeners.size === 0) this.unread.push(notice);
    this.listeners.forEach((fn) => fn(notice, key));
  }

  /** Ekran yokken biten işlemlerin sonuçları; bir kez verilir. */
  takeUnread(): Notice[] {
    const notices = this.unread;
    this.unread = [];
    return notices;
  }
}
