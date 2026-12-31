import assert from "node:assert/strict";
import { test } from "node:test";

import { buildChoice, repositoryKey, suggestedBuild, validBuildInfo } from "../src/renderer/lib/builds.ts";
import { draftToSpec, editableUpdate, newAppDraft, specToDraft, validateAppDraft, withBuild, withSource } from "../src/renderer/lib/management.ts";

const draft = () => ({ ...newAppDraft(), appId: "web", gitOwner: "team", gitRepo: "site" });

test("a project without a Dockerfile sends only what the user chose", () => {
  assert.equal(draftToSpec(draft()).build, undefined);
  assert.equal(draftToSpec(draft()).dockerfile_path, "Dockerfile");
  const auto = { ...withBuild(draft(), "auto"), buildStart: " npm start " };
  assert.deepEqual(draftToSpec(auto).build, { auto: true, kind: "", start: "npm start" });
  assert.equal(draftToSpec(auto).dockerfile_path, "");
  // Dosya sunan sitede yazılmış ama gizlenmiş komut gönderilmez.
  assert.deepEqual(draftToSpec({ ...auto, buildKind: "static" }).build, { auto: true, kind: "static", start: "" });
  for (const buildStart of ["a\nb", "x".repeat(1025)]) assert.equal(validateAppDraft({ ...auto, buildStart }), "form.invalid_start");
  assert.equal(validateAppDraft({ ...draft(), buildStart: "a\nb" }), null);
});

test("the choice needs github.com and a server that knows it", () => {
  assert.equal(buildChoice(draft()), true);
  assert.equal(buildChoice({ ...draft(), gitHost: "gitlab.com" }), true);
  assert.equal(buildChoice({ ...draft(), gitHost: "git.example.com" }), false);
  assert.equal(buildChoice(withSource(draft(), "image")), false);
  assert.equal(draftToSpec({ ...withBuild(draft(), "auto"), gitHost: "git.example.com" }).build, undefined);
  const spec = { ...draftToSpec(draft()), build: { auto: false, kind: "", start: "" } };
  assert.equal(buildChoice(specToDraft(spec), spec), true);
  assert.equal(buildChoice(specToDraft(spec), { ...spec, build: null }), false);
  assert.equal(buildChoice(specToDraft(spec), { ...spec, dockerfile_path: "a/Dockerfile" }), false);
});

test("editing sends all three build fields, and only when one changed", () => {
  const original = { ...draftToSpec(withBuild(draft(), "auto")), build: { auto: true, kind: "node", start: "npm start" } };
  const now = specToDraft(original);
  assert.equal(editableUpdate(now, original), null);
  assert.deepEqual(editableUpdate({ ...now, buildStart: "node x.js" }, original), { build: { auto: true, kind: "node", start: "node x.js" } });
  assert.deepEqual(editableUpdate({ ...now, build: "dockerfile" }, original), { build: { auto: false, kind: "", start: "" } });
});

test("the suggested health path follows the build until the user types one", () => {
  assert.equal(withBuild(draft(), "auto").healthPath, "/");
  assert.equal(withBuild(withBuild(draft(), "auto"), "dockerfile").healthPath, "/healthz");
  assert.equal(withBuild({ ...draft(), healthPath: "/up" }, "auto").healthPath, "/up");
});

test("only a recognised project without its own Dockerfile is left to Kadran", () => {
  const info = { supported: true, kind: "node", start: "npm start", problem: "" };
  assert.equal(suggestedBuild(info), "auto");
  for (const other of [{ ...info, kind: "dockerfile" }, { ...info, problem: "x" }, { ...info, supported: false }]) assert.equal(suggestedBuild(other), "dockerfile");
  for (const bad of [null, {}, { ...info, kind: "php" }, { ...info, start: null }, { ...info, kind: "" }]) assert.equal(validBuildInfo(bad), false, JSON.stringify(bad));
  assert.ok(validBuildInfo({ supported: false, kind: "", start: "", problem: "" }));
});

test("the server is asked only about a complete repository name", () => {
  assert.equal(repositoryKey(draft()), "github.com/team/site@main");
  for (const change of [{ gitRepo: "" }, { gitOwner: "a/b" }, { gitRepo: ".." }, { gitBranch: "" }, { gitBranch: "a b" }]) assert.equal(repositoryKey({ ...draft(), ...change }), "", JSON.stringify(change));
});
