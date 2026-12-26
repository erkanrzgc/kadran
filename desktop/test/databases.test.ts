import test from "node:test";
import assert from "node:assert/strict";
import { databaseLine, databaseReader } from "../src/renderer/lib/databases.ts";
import { validateManagementResult } from "../src/renderer/lib/management-results.ts";

test("database commands", () => {
  const name = "20261226T223000Z";
  assert.equal(databaseLine("redis", "restore", "shop", name), "redis restore shop " + name);
  for (const action of ["create","delete","backup","upgrade"] as const)
    assert.equal(databaseLine("db", action, "shop"), "db " + action + " shop");
  for (const id of ["-x","shop -skip-backup","a\n"]) assert.throws(() => databaseLine("db","delete",id));
  for (const bad of ["",name+" x","20261326T223000Z"]) assert.throws(() => databaseLine("db","restore","shop",bad));
  assert.throws(() => validateManagementResult("databases.list",{apps:[{id:"shop",db:{state:"absent"}}]}));
  assert.throws(() => validateManagementResult("databases.backups",{backups:[{name:"bad",size:"1"}]}));
});

test("only complete database reads pass", () => {
  const db = {state:"running", memory:"100", last:{name:"20261226T223000Z", size:"3"}};
  const apps = [{ id:"shop", db, redis:{state:"absent", memory:"0"} }];
  assert.deepEqual(validateManagementResult("databases.list", {apps}), {apps});
  for (const patch of [{id:"shop -x"}, {db:null}, {redis:{state:"ok",memory:"0"}}, {db:{...db,last:{}}}]) {
    assert.throws(() => validateManagementResult("databases.list", {apps:[{...apps[0], ...patch}]}));
  }
});

test("same refresh shares a read, next page waits for a fresh read", async () => {
  let reads = 0;
  let finish!: () => void;
  const gate = new Promise<void>((resolve) => { finish = resolve; });
  const page = databaseReader(async () => {
    const number = ++reads;
    await gate;
    return number;
  });
  const first = page();
  const a = first("one");
  const b = first("one");
  const next = page()("one");
  assert.equal(reads, 1);
  finish();
  assert.deepEqual(await Promise.all([a, b, next]), [1, 1, 2]);
});
