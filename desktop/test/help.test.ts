import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { join } from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

import { action } from "../src/renderer/lib/consoleKeys.ts";
import { CONTACT, GUIDES, SHORTCUTS } from "../src/renderer/lib/help.ts";

const desktop = fileURLToPath(new URL("..", import.meta.url));

test("her yardım satırının masaüstünde bir adresi var, fazlası yok", async () => {
  const go = await readFile(join(desktop, "internal", "bridge", "help.go"), "utf8");
  const pages = go.slice(go.indexOf("var helpPages"), go.indexOf("\n}\n"));
  const known = [...pages.matchAll(/^\t"([a-z-]+)":/gm)].map((m) => m[1]!);
  assert.deepEqual([...GUIDES, ...CONTACT].map((h) => h.topic).sort(), known.sort());
});

test("yazılan kısayollar gerçekten dinleniyor", async () => {
  const press = (keys: readonly string[], running = false) => {
    const key = ({ "↑": "ArrowUp", "↓": "ArrowDown" } as Record<string, string>)[keys.at(-1)!] ?? keys.at(-1)!;
    return action({ key, ctrlKey: keys[0] === "Ctrl", shiftKey: false, altKey: false, metaKey: false, running });
  };
  const want: Record<string, unknown> = { console: "toggle", complete: "complete", history: "history-up", stop: "cancel", clear: "clear" };
  for (const { key, keys } of SHORTCUTS) {
    if (key === "history") {
      assert.deepEqual(keys.map((name) => press([name])), ["history-up", "history-down"]);
    } else if (key === "search") {
      const app = await readFile(join(desktop, "src", "renderer", "App.tsx"), "utf8");
      assert.deepEqual(keys, ["Ctrl", "K"]);
      assert.match(app, /e\.key\.toLowerCase\(\) !== "k"/);
    } else assert.equal(press(keys, true), want[key], key);
  }
});
