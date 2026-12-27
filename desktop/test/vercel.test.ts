import test from "node:test";
import assert from "node:assert/strict";
import { projects, deployments, installed, failure, cardNote } from "../src/renderer/lib/vercel.ts";

test("Vercel", () => {
 const d = {id:"dpl_1",state:"READY",createdAt:10,commitMessage:"hello",rollbackEligible:false};
 const p = {id:"prj_x",name:"a.b",address:"a.example.org",production:d};
 const list = {projects:[p],incomplete:false};
 assert.deepEqual(projects(list),list);
 for (const autoAssignCustomDomains of [false,true]) {
   const site = {...p,autoAssignCustomDomains};
   assert.deepEqual(projects({...list,projects:[site]}).projects,[site]);
 }
 for (const autoAssignCustomDomains of [0,"false",null,{}])
   assert.throws(()=>projects({...list,projects:[{...p,autoAssignCustomDomains}]}));
 const empty = { ...p, address: "", production: null };
 assert.deepEqual(projects({projects:[empty], incomplete:true}).projects,[empty]);
 assert.throws(()=>projects({...list,projects:[p,p]}));
 assert.throws(()=>deployments([d,d]));
 assert.deepEqual(deployments([d]),[d]);
 for(const patch of [{name:".a"},{address:"https://a.org"},{address:"*.example.org"},{production:{}},{address:"a.org/path"}])
   assert.throws(()=>projects({...list,projects:[{...p,...patch}]}));
 for(const patch of [{state:1},{createdAt:0},{commitMessage:"a\nb"},{id:"-x"}]) assert.throws(()=>deployments([{...d,...patch}]));
 assert.throws(()=>projects({projects:[]}));
 assert.throws(()=>installed("true"));
 assert.equal(failure("Sign in with vercel login."),"vc.login");
 assert.equal(failure("Vercel request timed out."),"vc.timeout");
 assert.equal(failure("private"),"vc.error");
});

test("unknown write outcome", () => assert.equal(failure("Result unknown. Refresh."), "vc.unknown"));

test("Vercel kartı adları ya da neden görünmediklerini söyler", () => {
  const site = (name: string) => ({ id: "prj_" + name, name, address: "", production: null });
  const list = (names: string[], incomplete = false) => ({ projects: names.map(site), incomplete });
  assert.deepEqual(cardNote(null, null), { key: "resource.loading" });
  assert.deepEqual(cardNote(list(["blog", "shop"]), null), { names: "blog, shop" });
  assert.deepEqual(cardNote(list([]), null), { key: "vc.empty" });
  assert.deepEqual(cardNote(list([], true), null), { key: "vc.partial" });
  assert.deepEqual(cardNote(null, "Sign in with vercel login."), { key: "vc.signIn" });
  assert.deepEqual(cardNote(null, "Vercel request timed out."), { key: "vc.timeout" });
  // Hata, eski listeyle birlikte gelse de gizlenmez.
  assert.deepEqual(cardNote(list(["blog"]), "Vercel request timed out."), { key: "vc.timeout" });
});
