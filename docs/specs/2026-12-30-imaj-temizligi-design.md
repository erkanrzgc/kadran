# Silinen önizleme ve uygulamaların imajları (v0.32)

**Sonuç (K-213):** kullanıcı silinen uygulamanın tamamen gitmesini istedi. 1. seçenek yerine iş kullanıcının root yolundan yapıldı (`kadran leftovers`): imajlarla birlikte
veri ve yedekler de gider, yürütücüye satır ve yetki eklenmedi. Duran uygulamanın eski sürüm imajları kapsam dışı kaldı.

## Karardan önce

Kadran imaj silmez (K-089): silinen önizlemenin, silinen uygulamanın ve budanan sürümün `kadran/<uygulama>:<commit>` imajı diskte kalır. Önizleme her commit'te
yeni imaj ürettiği için en hızlı büyüyen odur. Dolan disk alarm verir, temizliği kullanıcı elle yapar.

İmaj silebilen tek süreç root yetkili `kadran-exec`tir. Bugün böyle bir çağrısı yok ve kodu 2998/3000 satır. Yani bu iş iki kuralı birden ilgilendirir:
"yeni yetkili yüzey yok" ve "en çok 3000 satır". Bu yüzden kodlanmadı.

## Seçenekler

1. **Dar bir çağrı (öneri).** `ImageRemove(app_id)`: yalnız `kadran/<app_id>` adlı ve hiçbir konteynerin kullanmadığı imajları siler. İstekte imaj adı yoktur, `force`
   kullanılmaz; başka programın imajı temsil edilemez. Önizleme silinince, uygulama silinince ve `kadran prune` sonunda çağrılır. Geri dönülecek sürümün konteyneri
   durduğu için onun imajı silinemez. Tahmin 35 satır; Docker istemcisindeki iki benzer istek işlevi birleştirilerek 3000'in altında kalınmaya çalışılır, sığmazsa ayrıca sorulur.
2. **Yetki eklemeden:** Overview'da "kullanılmayan imajlar" uyarısı ve kullanıcının çalıştıracağı hazır komut. Güvenlik yüzeyi değişmez, temizlik elle kalır.
3. **Zamanlanmış `docker image prune`:** satır az, ama root yetkili yeni bir servis demektir ve Kadran'ın olmayan imajları da siler. Önerilmez.

## Ele geçmiş kadrand ne yapabilir (1. seçenek)

Kadran imajlarını silebilir: sonraki geri dönüş ya da yeniden oluşturma imajı yeniden derler, yani hizmet yavaşlar ya da durur. Bugün de konteynerleri durdurup silebiliyor;
yeni bir okuma ya da yazma yolu açılmaz.

## Çözülmeyen

Çok aşamalı derlemenin etiketsiz ara imajları (Go derleme aşaması 1,91 GB göründü, gerçek payı ölçülmedi) hangi uygulamaya ait olduğunu taşımaz; 1. seçenek onları silmez.
