/** Sunucunun oturum seçeneği (K-177): `kadran session policy` ile aynı adlar. */
export const SIGN_IN_POLICIES = ["ssh", "7d", "8h"] as const;
export type SignInPolicy = (typeof SIGN_IN_POLICIES)[number];

export interface SignIn {
  policy: SignInPolicy;
  /** Sunucu 7 günü bilmiyor. */
  upgrade: boolean;
}

export function parseSignIn(value: unknown): SignIn {
  const v = value as Partial<SignIn> | null;
  if (!v || !SIGN_IN_POLICIES.includes(v.policy as SignInPolicy) || typeof v.upgrade !== "boolean") {
    throw new Error("invalid session.status response; refresh and check the server version");
  }
  return { policy: v.policy as SignInPolicy, upgrade: v.upgrade };
}
