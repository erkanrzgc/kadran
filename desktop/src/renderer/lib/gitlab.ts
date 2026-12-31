/** GitLab bağlantısının durumu (K-215): `{connection}`. Anahtarın kendisi hiç gelmez. */

export interface GitLabConnection {
  connected: boolean;
  /** Anahtar bitti ya da GitLab onu reddetti. */
  reconnectRequired: boolean;
  /** Anahtarın bittiği gün (YYYY-AA-GG, UTC); GitLab söylemediyse boş. */
  expires: string;
}

const isRecord = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v);

/** protojson boş alanı da yazabilir, yazmayabilir de; biçimi bozuk yanıt hatadır, "bağlı değil" değil. */
export function parseGitLabConnection(value: unknown): GitLabConnection {
  const c = isRecord(value) ? value.connection : undefined;
  if (!isRecord(c) || ![c.connected ?? false, c.reconnect_required ?? false].every((flag) => typeof flag === "boolean")) throw new Error("invalid GitLab status");
  const end = typeof c.expires_at === "string" && /^\d{4}-\d{2}-\d{2}T/.test(c.expires_at) ? c.expires_at.slice(0, 10) : "";
  return { connected: c.connected === true, reconnectRequired: c.reconnect_required === true, expires: end };
}
