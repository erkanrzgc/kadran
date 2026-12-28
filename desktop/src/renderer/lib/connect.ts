import { quoted } from "./updates.ts";

/** Sunucudaki yetkisiz istemci hesabı; kurulumu o açar, kurulum onunla yapılamaz. */
const CLIENT_USER = "kadran-client";
const MAX_PORT = 65_535;
/** `-` ile başlayan ad ssh'ta seçenek olurdu; ikisi de harf, rakam ya da alt çizgiyle başlar. */
const USER = /^\w[\w.-]*$/;
const HOST = /^(?:\w[\w.-]*|\[[\da-f:.]+\])(?::(\d{1,5}))?$/i;
/** Köşeli parantezsiz IPv6: en az iki iki nokta, port yazılamaz. */
const BARE_IPV6 = /^[\da-f]*:[\da-f:.]*:[\da-f:.]*$/i;

export interface NewMachine {
  /** Kurulumu yapan hesap; root değilse parolasız sudo ister. */
  admin: string;
  /** Portsuz adres; ad yazılmazsa sunucunun adı bu olur. */
  host: string;
  /** Kullanıcının bu bilgisayarda çalıştıracağı kurulum satırı. */
  install: string;
  /** Kurulumdan sonra bağlanılacak hedef. */
  target: string;
}

/** Yazılan adres (ya da sağlayıcının verdiği `ssh …` satırı). Adres değilse null: yarım yazıdan komut üretilmez. */
export function newMachine(input: string): NewMachine | null {
  const text = input.trim().replace(/^ssh\s+/, "");
  const at = text.indexOf("@");
  const user = at < 0 ? "root" : text.slice(0, at);
  const address = text.slice(at + 1);
  if (!USER.test(user)) return null;
  const match = HOST.exec(address);
  if (!match && !BARE_IPV6.test(address)) return null;
  const port = match?.[1];
  if (port !== undefined && (Number(port) < 1 || Number(port) > MAX_PORT)) return null;
  const admin = user === CLIENT_USER ? "root" : user;
  return {
    admin,
    host: port === undefined ? address : address.slice(0, -port.length - 1),
    install: `kadran bootstrap ${admin === "root" ? "" : "-sudo "}${quoted(`${admin}@${address}`)}`,
    target: `${CLIENT_USER}@${address}`,
  };
}
