# Port kapatma (v0.31, K-189)

Güvenlik sayfası dinlenen portları gösteriyor. Bu dilim, seçilen bir portu dışarıya kapatır ve geri açar. SSH hiçbir yolla kapanmaz.

## Karar

- **Yalnız engelleme listesi.** Varsayılan kabul kalır; seçilen port/protokol çifti kapanır. `open` yalnız Kadran'ın engelini kaldırır.
- **Bağımsız nftables tablosu** `inet kadran_ports`. Operatörün, Docker'ın, ufw'nin ve fail2ban'ın kurallarına dokunulmaz; `flush ruleset` yok.
- **Yeni daemon yetkisi yok.** Komutlar yöneticinin kendi SSH'ı üzerinden root olarak koşar (K-188 ile aynı yol). kadrand ve executor değişmez.
- **Tek betik** `deploy/ports/kadran-ports.sh` → `/usr/local/lib/kadran/ports` (root, 0755). CLI ince kalır: betiği çağırır.

```nft
table inet kadran_ports {
  set blocked { type inet_proto . inet_service; flags timeout; }
  chain inbound {
    type filter hook input priority filter - 10; policy accept;
    iifname != "lo" tcp flags & (fin | syn | rst | ack) == syn meta l4proto . th dport @blocked counter drop
    iifname != "lo" meta l4proto udp ct state new meta l4proto . th dport @blocked counter drop
  }
  chain forwarded {
    type filter hook forward priority filter - 10; policy accept;
    ct state new ct status dnat meta l4proto . ct original proto-dst @blocked counter drop
  }
}
```

## Ölçülenler (deneme makinesi, nftables 1.0.9)

| Soru | Sonuç |
|---|---|
| Süreli öğe kendiliğinden kalkıyor mu | Evet, IPv4 ve IPv6 yeniden açıldı |
| Süreliden kalıcıya geçişte boşluk | 40 geçiş, 722 bağlantı denemesi, 0 açık |
| Süresi dolmuş öğeyi silmek | İşlemin tümünü düşürür; `add` + `delete` + `add` tek işlemde düşmez |
| TCP'de `ct state new` | Conntrack sonradan devreye girince açık bağlantıyı kopardı; SYN eşleşmesi koparmadı |
| Yalnız `input` zinciri | Docker'ın yayınladığı IPv4 portu açık kaldı |
| `input` + `forwarded` | Docker'ın yayını IPv4 ve IPv6'da kapandı; makinenin kendisi ve konteynerden uzaktaki aynı porta çıkış çalıştı |
| `fib daddr type local` | Her çekirdekte yok; kullanılmaz |

## Komutlar

```text
kadran security ports [-sudo] <target>
kadran security close [-sudo] <port/proto> <target>
kadran security open  [-sudo] <port/proto> <target>
```

Port `1..65535`, protokol `tcp|udp`; CLI ve betik ayrı ayrı doğrular. Sınıf ve onay `security unban` ile aynı (root sınıfı, sunucu adı, yerel kutu).

## Kapatma sırası

1. **A bağlantısı** `hold <proto> <port>`: korunan portları bulur, öğeyi `timeout 90s` ile ekler, `/run/kadran-ports/pending` içine rastgele kimlik, çift ve bitiş anını yazar, kimliği döndürür.
2. **B bağlantısı**, ayrı bir `ssh` süreci ve yeni TCP bağlantısı (`ControlMaster=no`, `ControlPath=none`): `keep <kimlik>`. Korunan portları yeniden bulur, kaydı ve öğeyi doğrular, listeyi kalıcı yazar, öğeyi tek işlemde kalıcıya çevirir. Arada ölürse engel süreyle kalkar ve `ports` "out of sync" der; çekirdek reddederse liste geri alınır.
3. B bağlanamazsa hiçbir şey yapılmaz: çekirdek süresi dolunca engel kalkar. Ayrı zamanlayıcı yok; istemci ölse de, SSH kopsa da, systemd takılsa da aynı.

`open` erişimi genişletir; tek bağlantıda biter. İki komut da kendi kilidini alır (`/run/kadran-ports/lock`, en çok 10 sn).

## Korunan portlar

22, 80, 443 (tcp ve udp), `sshd -T` içindeki her `port` ve `listenaddress` portu, `ssh.socket`/`sshd.socket` `Listen` portları, dinleyen `sshd` süreçlerinin portları ve `SSH_CONNECTION`ın dördüncü alanı.
Keşif yapılamazsa kapatma reddedilir; boş liste "korunan yok" sayılmaz. `hold`, `keep` ve açılışta yeniden hesaplanır.

## Kalıcılık

- `/etc/kadran/ports.conf`: satır başına `tcp 3306`. root, 0600; sembolik bağ ve bozuk satır reddedilir; geçici dosya + `rename`.
- `kadran-ports.service`: oneshot, `RemainAfterExit`, `ConditionPathExists=/etc/kadran/ports.conf`, betiği `boot` ile çağırır. Korunan bir porta denk gelen kayıt uygulanmaz ve günlükte söylenir.
- **Bilinen sınır:** engelli bir porta sonradan SSH taşınırsa, yeniden başlatmaya ya da `open`a kadar o porttan girilemez. `ports` bunu "blocked, but SSH uses it" diye gösterir. README söyler.

## Listeleme

`ports` her dinleyicinin portunu, süreç adını (yol, argüman, PID yok), Docker'ın dışarı yayınladıklarını ve durumu gösterir (yalnız loopback dinleyen portlar listelenmez): `open`, `protected`, `blocked`. Dosya ile çekirdek ayrıysa `out of sync` der. nft yoksa listeler; `close`, "install nftables first" der ve hiçbir şey kurmaz.

## Bu dilimde yok

İzin listesi, adres bazlı kural, port aralığı, sağlayıcı güvenlik duvarı, masaüstü düğmesi (sonraki parça: betik dilimi gerçek makinede kanıtlandıktan sonra).

## Testler

- Betik: sahte `nft`, `sshd`, `ss`, `systemctl`, `docker` ile `scripts/check-ports.sh` (korunan portların her kaynağı, keşif hatası, yanlış/eski kimlik, süresi dolmuş kayıt, bozuk liste, sembolik bağ, eşzamanlı işlem, nft hatasında listenin eski kalması).
- CLI: iki ayrı `ssh` çağrısı, B başarısızken kalıcı yazım olmaması.
- Gerçek nft: `ip netns` ile IPv4/IPv6, TCP/UDP, Docker yayını, geri yüz.
- `scripts/mutate-ports.sh`.
