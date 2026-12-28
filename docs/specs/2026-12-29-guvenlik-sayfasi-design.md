# Güvenlik sayfası — tasarım (kullanıcı 29 Aralık 2026'da onayladı)

**İstek (kullanıcı, 28 Aralık):** başarısız girişler, yasaklı adresler ve yasağı kaldırma; fail2ban'ı onayla kurma; açık portlar ve
gereksizini onayla kapatma (SSH asla kapanmaz); bekleyen güncellemeler.

## Yaklaşımlar

| | Nasıl | Artı | Eksi |
|---|---|---|---|
| **A. Yetkisiz okuyucu + yönetici SSH (öneri)** | Sunucuda root olmayan bir zamanlayıcı yalnız sayıları yazar, kadrand okur. Değiştiren her komut `kadran security …` olarak senin yönetici SSH'ınla gider (`kadran notify` gibi) | Sunucuda yeni ayrıcalıklı program yok; kadrand ele geçse bile güvenlik duvarına dokunamaz; K-185'in denenmiş yolu | Adres listesi ve düğmeler yönetici hedefi ister |
| B. Root yardımcı program (Codex'in önerisi) | `kadran-security` ikilisi, imzalı tek kullanımlık onaylar | Telefon kodu sunucuda denetlenir | Yeni ayrıcalıklı yüzey, imza düzeni, "least privilege" kuralına istisna |
| C. Executor'ı genişletmek | Yeni RPC'ler | Tek yol | Executor'ın satır bütçesi dolu, ağa kapalı; kadrand'a makine yönetimi verirdi |

## Ölçülenler (29 Aralık)

| Soru | Sonuç |
|---|---|
| Root olmayan birim (`DynamicUser`, yetki kümesi boş) neyi okuyor | Dinlenen portlar ve bekleyen güncellemeler (21, 18'i güvenlik): evet. Başarısız girişler: yalnız `systemd-journal` grubuyla. fail2ban günlüğü: yalnız `adm` grubuyla |
| fail2ban soketi | Yalnız root (0700). Yasağı kaldırmak yönetici SSH'ı ister |
| Ubuntu 24.04'te `apt install fail2ban` sonrası (deneme makinesi) | Etkin ama **çalışmıyordu**; elle başlatınca çalıştı |
| `nftables` paketi yokken yasak | `fail2ban-client` "1 yasaklı" diyor, **hiçbir şey engellenmiyor** (günlükte "Failed to execute ban"). Sayfa bu durumu "korunuyor" gösteremez |
| Hetzner (yalnız okuma) | `nft` var; "yasaklı 1" ile nft kümesindeki adres sayısı aynı; başarısız yasak 0; SSH'ta parola kapalı |

## Kararlar

1. **Sayılar dosyada, adresler değil.** Okuyucu `/run/kadran-guard.status` dosyasına sayı ve durum yazar. IP'ler kişisel veri (K-180): yalnız
   `kadran security bans` ile, istenince, konsolda görünür; diske, günlüğe ve geçmişe yazılmaz.
2. **"Korunuyor" yalnız kanıtla.** fail2ban çalışıyor, sshd hapsi açık ve başarısız yasak satırı yoksa. Kayıt eski ya da eksikse "bilinmiyor".
3. **fail2ban kurulumu** `nftables`ı da kurar, servisi başlatır, sshd'nin gerçek portunu yazar, belge aralığından bir adresi yasaklayıp nft
   kümesinde görür, sonra kaldırır. Görmezse "kuruldu" demez. Var olan ayarın üstüne yazmaz.
4. **Port kapatma** kendi nft tablosunda tek kural; başka kurala dokunmaz. 90 saniyelik geri alma sayacı kurulur, yeni bir SSH bağlantısı
   açılabilirse kalıcı olur, açılamazsa kendiliğinden geri döner. sshd'nin dinlediği portlar, 22, 80 ve 443 hiç kapatılamaz.
5. **Docker'ın yayınladığı port** ayrı gösterilir ve kapatılamaz: Docker'ın yönlendirmesi INPUT kurallarından geçmez, "kapattık" demek yanlış olurdu.
6. **"Açık" değil "dinliyor" yazılır.** Bulut sağlayıcının duvarı sunucudan görünmez.
7. **Güncelleme** önce ne kurulacağını gösterir, paket kaldıran planı reddeder, yeniden başlatmaz; gerekiyorsa söyler.
8. Her değiştiren komut ClassRoot: konsolda sunucu adını yazma ve yerel onay kutusu (K-169).

## Sıra

- **v0.30:** okuyucu, sayfa, `security status|bans|unban|fail2ban|updates`.
- **v0.31:** port kapatma. SSH'ı kilitleme riski olan tek parça; ayrı denenir (özel port, soketle açılan sshd, IPv6, bağlantı kopması).

## Açık sorular

- Debian 13'te (GCP) `sshd-session` süreç adıyla fail2ban süzgeci eşleşiyor mu: **ölçülmedi**.
- Okuyucunun e2-micro'daki yükü: **ölçülmedi**.
