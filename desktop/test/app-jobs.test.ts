import { test } from "node:test";
import assert from "node:assert/strict";
import { backupRestoreLine, deployCommandLine, filesLine, leftoversLine, limitLine, MAX_COMMAND, pruneLine, quoteWord, sleepLine, uninstallLine, validCommand } from "../src/renderer/lib/app-jobs.ts";

/** internal/console/line.go'daki sözcük ayırma: tırnak içi olduğu gibi, yan yana parçalar tek sözcük. */
function words(line: string): string[] {
  const out: string[] = [];
  let word = "", inside = false, quote = "";
  for (const c of line) {
    if (quote) { if (c === quote) quote = ""; else word += c; }
    else if (c === "'" || c === '"') { quote = c; inside = true; }
    else if (c === " ") { if (inside) out.push(word); word = ""; inside = false; }
    else { assert.ok(!"|<>;&`".includes(c), `tırnaksız kabuk işareti: ${line}`); word += c; inside = true; }
  }
  assert.equal(quote, "", `kapanmayan tırnak: ${line}`);
  return inside ? [...out, word] : out;
}

test("komut konsolda yazıldığı gibi okunur", () => {
  for (const command of ["migrate", "npm run migrate", "a && b | c; d > e", "echo 'bir'", `echo "iki"`, `sh -c 'echo "üç"' && x`, "'", `"'"`, "$(date)"]) {
    assert.deepEqual(words(deployCommandLine("blog", "pre", command)), ["app", "update", "-pre-deploy", command, "blog"]);
  }
  assert.equal(deployCommandLine("blog", "post", ""), "app update -post-deploy= blog");
});

test("yazılamayacak komut hazırlanmaz", () => {
  for (const command of [" ", "a\nb", "a\u202eb", "a\u2028b", "x".repeat(MAX_COMMAND + 1), "'\"".repeat(MAX_COMMAND / 4)]) {
    assert.equal(validCommand(command), false);
    assert.throws(() => deployCommandLine("blog", "pre", command), /invalid/);
  }
  assert.throws(() => deployCommandLine("-live", "pre", "x"), /invalid/);
  assert.throws(() => deployCommandLine("a b", "pre", ""), /invalid/);
});

test("dosya satırı klasörü tek sözcük taşır", () => {
  assert.equal(filesLine("blog", "/app/data"), "app files blog /app/data");
  assert.deepEqual(words(filesLine("blog", "/app/my data")), ["app", "files", "blog", "/app/my data"]);
  assert.throws(() => filesLine("blog", "data"), /invalid/);
  assert.equal(quoteWord("/a'b"), `"/a'b"`);
});

test("uyutma satırı sunucunun kabul ettiği süreyi yazar", () => {
  assert.equal(sleepLine("blog", 30), "app update -sleep-after 30m blog");
  assert.equal(sleepLine("blog", 0), "app update -sleep-after 0 blog");
  for (const minutes of [4, 10081, 7.5, -5, NaN]) assert.throws(() => sleepLine("blog", minutes), /invalid/);
  assert.throws(() => sleepLine("-x", 30), /invalid/);
  assert.equal(limitLine("blog", 60), "app update -rate-limit 60 blog");
  assert.equal(limitLine("blog", 0), "app update -rate-limit 0 blog");
  for (const n of [29, 100_001, 60.5, -60, NaN]) assert.throws(() => limitLine("blog", n), /invalid/);
  assert.throws(() => limitLine("-x", 60), /invalid/);
});

test("cleanup and restore lines", () => {
  assert.equal(pruneLine("blog", true), "prune -dry-run blog");
  assert.equal(pruneLine("blog", false), "prune blog");
  assert.throws(() => pruneLine("-all", false), /invalid/);
  assert.equal(leftoversLine("blog"), "leftovers remove blog");
  assert.equal(leftoversLine(null), "leftovers remove -all");
  assert.throws(() => leftoversLine("-all"), /invalid/);
  assert.equal(uninstallLine("keep"), "uninstall -keep-data");
  assert.equal(uninstallLine("delete"), "uninstall -delete-data");
  assert.equal(backupRestoreLine("/var/lib/kadran/backups/kadran-20261230T120000Z.db"), "backup restore kadran-20261230T120000Z.db");
  for (const path of ["", "/x/kadran.db", "/x/kadran-20261230T120000Z.db root@other", "/x/kadran-20261230T120000Z.db/"]) assert.equal(backupRestoreLine(path), null);
});
