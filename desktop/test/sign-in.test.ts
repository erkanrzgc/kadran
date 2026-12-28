import { test } from "node:test";
import assert from "node:assert/strict";

import { isFreshCodeError } from "../src/renderer/lib/errors.ts";
import { bump, isSignInLine } from "../src/renderer/lib/consoleTarget.ts";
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
  for (const line of ["session policy 7d", "kadran session policy ssh", "totp enable", "totp disable"]) assert.equal(isSignInLine(line), true, line);
  for (const line of ["session", "totp status", "status", "app delete session"]) assert.equal(isSignInLine(line), false, line);
});

test("a finished command only touches its own server", () => {
  const before = { a: 1, b: 4 };
  assert.deepEqual(bump(before, "a"), { a: 2, b: 4 });
  assert.deepEqual(before, { a: 1, b: 4 });
  assert.deepEqual(bump({}, "c"), { c: 1 });
});
