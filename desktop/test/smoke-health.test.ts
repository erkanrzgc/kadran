import assert from "node:assert/strict";
import { test } from "node:test";
import { runInNewContext } from "node:vm";

import { openHealthy, type Page } from "./smoke/journey.ts";

test("iki yoklama arasında kaybolan Healthy gözlenir, izleyici kapanır", async () => {
  let notify: (() => void) | undefined;
  const health = { textContent: "" };
  const card = {
    scrollIntoView() {},
    getBoundingClientRect: () => ({ width: 40, height: 40, left: 0, top: 0 }),
    click() {
      assert.ok(notify);
      health.textContent = "Healthy";
      notify();
      health.textContent = "Attention required";
      notify?.();
    },
  };
  const context = {
    window: {},
    document: {
      querySelector: (s: string) => s.includes("health") ? health : card,
      elementFromPoint: () => card,
    },
    MutationObserver: class {
      constructor(cb: () => void) { notify = cb; }
      observe() {}
      disconnect() { notify = undefined; }
    },
  };
  await openHealthy({ evaluate: async (code: string) => runInNewContext(`(${code})`, context) } as Page, "fake@flaky");
  assert.equal(notify, undefined);
});
