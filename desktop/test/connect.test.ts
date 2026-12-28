/** "Connect a machine": yazılan adresten kurulum satırı ve kurulumdan sonraki hedef. */
import assert from "node:assert/strict";
import { test } from "node:test";

import { newMachine } from "../src/renderer/lib/connect.ts";

test("kurulum: kullanıcı yazılmazsa root, başka kullanıcı sudo ile", () => {
  assert.deepEqual(newMachine("203.0.113.8"), { admin: "root", host: "203.0.113.8", install: "kadran bootstrap root@203.0.113.8", target: "kadran-client@203.0.113.8" });
  assert.equal(newMachine("  root@srv.example.com ")?.install, "kadran bootstrap root@srv.example.com");
  assert.deepEqual(newMachine("ubuntu@203.0.113.8"), { admin: "ubuntu", host: "203.0.113.8", install: "kadran bootstrap -sudo ubuntu@203.0.113.8", target: "kadran-client@203.0.113.8" });
});

test("sağlayıcının verdiği ssh satırı yapıştırılabilir; port kaybolmaz", () => {
  assert.equal(newMachine("ssh root@203.0.113.8")?.install, "kadran bootstrap root@203.0.113.8");
  const other = newMachine("ubuntu@203.0.113.8:2222");
  assert.equal(other?.install, "kadran bootstrap -sudo ubuntu@203.0.113.8:2222");
  assert.equal(other?.target, "kadran-client@203.0.113.8:2222");
  assert.equal(newMachine("2001:db8::1")?.target, "kadran-client@2001:db8::1");
  assert.equal(newMachine("root@[2001:db8::1]:2222")?.install, "kadran bootstrap 'root@[2001:db8::1]:2222'");
});

test("kadran-client kurulum yapamaz: satır yönetici hesabıyla yazılır", () => {
  assert.equal(newMachine("kadran-client@203.0.113.8")?.install, "kadran bootstrap root@203.0.113.8");
});

test("adres olmayan yazıdan komut çıkmaz: seçenek, ek komut, boşluk, bozuk port", () => {
  for (const bad of ["", "  ", "-oProxyCommand=calc", "root@-oProxyCommand=calc", "-x@srv", "-v", "root@-v", "srv;calc", "srv calc", "ssh -p 22 srv", "$(calc)", "srv'", "@srv", "root@", "a@b@c", "srv:0", "srv:70000", "srv:abc", "https://srv", "[2001:db8::1", "/run/kadran/api.sock"]) {
    assert.equal(newMachine(bad), null, bad);
  }
});
