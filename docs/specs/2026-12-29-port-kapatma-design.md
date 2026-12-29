# Port kapatma (v0.31, K-189)

Güvenlik sayfası dinlenen portları gösteriyor. Bu dilim, seçilen bir portu dışarıya kapatır ve geri açar. Kapatmadan önce SSH erişiminin kullandığı portlar denetlenir.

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
3. B bağlanamazsa çekirdek süre dolunca engeli kaldırır. Geri alma için systemd gerekmez.

`open` erişimi genişletir; tek bağlantıda biter. İki komut da kendi kilidini alır (`/run/kadran-ports/lock`, en çok 10 sn).

## Korunan portlar

22, 80, 443 ve bulunan SSH portları TCP ve UDP için korunur. SSH kaynakları arasında
`sshd -T` çıktısındaki `port` ve `listenaddress` (harf boyutu önemsiz), dinleyen
`sshd` süreçleri ve `SSH_CONNECTION`ın dördüncü alanı bulunur.

`ssh.socket` ve `sshd.socket` her zaman sorgulanır. Ayrıca `systemctl list-units --type=socket --plain --no-legend --all`
çıktısındaki soketlerin `Listen`, `Accept` ve `Triggers` alanları okunur. TCP dinleyen özel
soketin tetiklediği hizmetin (`Accept=yes` için aynı adlı `@.service` şablonunun)
`systemctl cat` metninde `sshd` geçiyorsa TCP dinleme portları da SSH listesine girer.
Cockpit gibi diğer hizmetler kapatılabilir. Keşif başarısız olursa kapatma reddedilir.

`list`, `hold` ve `keep` ayrıca `openvpn`, `tailscaled`, `charon`, `wireguard-go`,
`zerotier-one` ve `nebula` süreçlerinin dinlediği protokol ve port çiftlerini korur.
Sahibi görünmeyen UDP dinleyicileri de WireGuard olabileceğinden korunur.
Kısıtlı `boot` birimi süreç adlarını göremediği için bu VPN kuralını uygulamaz.

## Kalıcılık

- `/etc/kadran/ports.conf`: satır başına `tcp 3306`. root, 0600; sembolik bağ ve bozuk satır reddedilir; geçici dosya + `rename`.
- `kadran-ports.timer` açılışta hemen ve 15 dakikada bir `kadran-ports.service` birimini tetikler. Liste varsa oneshot birim `boot` çalıştırır. İlk timer kurulumunda `enable --now` çağrılır. Yükseltme kapalı timer'ı açmaz. Servis veya timer maskeliyse kurulum bu üç dosyayı atlar.
- `boot` eksik tabloyu kurar, kayıtları ekler ve korunan canlı öğeleri aynı nft işleminde `add` ve `delete` ile kaldırır. Korunan kayıt dosyada kalır. Kalıcı olarak kaldırmak için `open` kullanılır.

## Durum kaydı

`hold`, `keep`, `open` ve `boot` sonunda kilit bırakılmadan nft yeniden okunur.
Yalnız listede kayıtlı ve çekirdekte süresiz bulunan çiftler yazılır.
Örnek satır `v1 1798502400 blocked=tcp/3306,udp/53`. Zaman Unix saniyesidir.
Boşsa `blocked=-` yazılır. 64 çifti aşarsa ilk 64'ten sonra ` more=1` eklenir.
Adres ve süreç bilgisi yoktur.

`/run/kadran-ports-status/kadran-ports.status` (root, 0644) aynı dizinde geçici
dosya ve yeniden adlandırmayla yayımlanır. Atomik değişim için üst dizine yazma
izni gerekir. Bu yüzden `RuntimeDirectory` yalnız kilit ve durum dizinlerini açar,
`ProtectSystem=strict` korunur. Yalnız durum dizini 0755 olur, kilit ve onay
dizini 0700 kalır. `RuntimeDirectoryPreserve=yes` birim bitince kaydı korur.

## Listeleme

`ports` her dinleyicinin portunu, süreç adını (yol, argüman, PID yok), Docker'ın dışarı yayınladıklarını ve durumu gösterir (yalnız loopback dinleyen portlar listelenmez): `open`, `protected`, `blocked`. Dosya ile çekirdek ayrıysa `out of sync` der. nft yoksa listeler; `close`, "install nftables first" der ve hiçbir şey kurmaz.

## Bu dilimde yok

İzin listesi, adres bazlı kural, port aralığı, sağlayıcı güvenlik duvarı, masaüstü düğmesi (sonraki parça: betik dilimi gerçek makinede kanıtlandıktan sonra).

## Testler

- Betik: sahte `nft`, `sshd`, `ss`, `systemctl`, `docker` ile `scripts/check-ports.sh` (korunan portların her kaynağı, keşif hatası, yanlış/eski kimlik, süresi dolmuş kayıt, bozuk liste, sembolik bağ, eşzamanlı işlem, nft hatasında listenin eski kalması).
- CLI: iki ayrı `ssh` çağrısı, B başarısızken kalıcı yazım olmaması.
- Gerçek nft: `ip netns` ile IPv4/IPv6, TCP/UDP, Docker yayını, geri yüz.
- `scripts/mutate-ports.sh`.
