/** Ekranda görünen satır: Go'nun Redact'ı ile ortak örnekler ve yalnız arayüzün gördüğü hâller. */

import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";

import { hasSecret, maskSecretWords, splitWords } from "../src/renderer/lib/consoleRedact.ts";

test("ortak örnekler Go'daki Redact ile aynı sonucu verir", async () => {
  const cases = JSON.parse(await readFile(new URL("../internal/console/testdata/redact.json", import.meta.url), "utf8")) as { line: string; want: string }[];
  assert.ok(cases.length > 20);
  for (const { line, want } of cases) {
    assert.equal(maskSecretWords(line), want, line);
    assert.equal(hasSecret(line), line !== want, line);
  }
});

test("Go'nun reddedeceği satırda da değer görünmez", () => {
  const cases: Record<string, string> = {
    'app update -env "TOKEN=acik kalan sir': "app update -env TOKEN=***",
    "app update -env TOKEN=a;sir web": "app update -env TOKEN=*** web",
    "app update -env\tTOKEN=sir web": "app update -env ***",
    "app update -env TOKEN=a\tsir web": "app update -env TOKEN=*** ***",
    "app update -env -env sir": "app update -env *** sir",
  };
  for (const [line, want] of Object.entries(cases)) assert.equal(maskSecretWords(line), want, JSON.stringify(line));
});

test("gizli değer yoksa satır yazıldığı gibi kalır", () => {
  assert.equal(maskSecretWords("app  delete 'web'"), "app  delete 'web'");
  assert.deepEqual(splitWords(`a "b c"d '' e`), ["a", "b cd", "", "e"]);
});
