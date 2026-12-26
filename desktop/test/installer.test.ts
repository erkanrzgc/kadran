import assert from "node:assert/strict";
import { test } from "node:test";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

const read = (path: string) => readFileSync(fileURLToPath(new URL(path, import.meta.url)), "utf8");
const nsi = read("../installer/kadran.nsi");

test("the desktop installs away from the CLI's directory", () => {
  const cli = /'Programs\\(\w+)'/.exec(read("../../scripts/get-kadran.ps1"))?.[1];
  const app = /^!define DIR "(\w+)"$/m.exec(nsi)?.[1];
  assert.ok(cli && app, "could not read both directories");
  // Windows büyük/küçük harf ayırmaz.
  assert.notEqual(app.toLowerCase(), cli.toLowerCase());
  assert.match(nsi, /^InstallDir "\$LOCALAPPDATA\\Programs\\\$\{DIR\}"$/m);
});

test("the setup asks for no administrator rights and deletes no tree", () => {
  assert.match(nsi, /^RequestExecutionLevel user$/m);
  assert.doesNotMatch(nsi, /^\s*RMDir\s+\/r/im);
});
