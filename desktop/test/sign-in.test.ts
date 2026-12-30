import { test } from "node:test";
import assert from "node:assert/strict";

import { isFreshCodeError } from "../src/renderer/lib/errors.ts";
import { bump, isConnectionLine, isSessionLine, isSignInLine } from "../src/renderer/lib/consoleTarget.ts";
import { parseSignIn } from "../src/renderer/lib/sign-in.ts";

test("sign-in answer is checked before it is shown", () => {
  assert.deepEqual(parseSignIn({ policy: "7d", upgrade: false }), { policy: "7d", upgrade: false });
  for (const bad of [null, {}, { policy: "30d", upgrade: false }, { policy: "8h" }]) assert.throws(() => parseSignIn(bad), /invalid session.status/);
});

test("only the server's fresh code request goes to the console", () => {
  assert.equal(isFreshCodeError(new Error("call failed: rpc error: code = Unauthenticated desc = fresh code needed: this action needs a current code")), true);
  assert.equal(isFreshCodeError(new Error('TOTP is on for this server: sign in with "kadran login"')), false);
  assert.equal(isFreshCodeError(new Error("app delete: no app named fresh code needed")), false);
});

test("a typed sign-in change refreshes the card, other lines do not", () => {
  for (const line of ["session policy 7d", "session -s gcp policy 7d", "kadran session policy ssh", "totp enable", "totp disable"]) assert.equal(isSignInLine(line), true, line);
  for (const line of ["session", "totp status", "status", "app delete session"]) assert.equal(isSignInLine(line), false, line);
});

test("a finished command only touches its own server", () => {
  const before = { a: 1, b: 4 };
  assert.deepEqual(bump(before, "a"), { a: 2, b: 4 });
  assert.deepEqual(before, { a: 1, b: 4 });
  assert.deepEqual(bump({}, "c"), { c: 1 });
});

test("signing in or out by hand restarts the live traffic", () => {
  for (const line of ["login", "kadran login", "logout", " kadran  logout ", '"logout"', "'log'out", 'kadran "login"', "session policy 7d", '"session" policy 7d', "totp disable"]) assert.equal(isSessionLine(line), true, line);
  for (const line of ["logs login", "app show login", "status", ""]) assert.equal(isSessionLine(line), false, line);
});

test("GitHub bağlantısını değiştiren satır Integrations sayfasını yeniler; okuyan satır yenilemez", () => {
  for (const line of ["github disconnect", "kadran github connect", '"github" disconnect', "github -s gcp disconnect", "github --s=gcp disconnect", "cloudflare connect", "kadran cloudflare disconnect"]) assert.equal(isConnectionLine(line), true, line);
  for (const line of ["github status", "github -s gcp status", "github -s=gcp status", "app show github", "cloudflare status", "notify gmail", ""]) assert.equal(isConnectionLine(line), false, line);
});
