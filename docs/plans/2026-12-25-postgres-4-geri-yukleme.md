# Uygulama başına Postgres, PR 4: geri yükleme ve yama

**Amaç:** Seçilen yedeğe tek komutla dönülür; Postgres yaması tek komutla alınır; kaybolan imaj ve silinen `DATABASE_URL`
onarılabilir. Bu PR bitince özellik ilk kez yayınlanabilir.

**Tasarım:** [2026-12-23-uygulama-postgres-design.md](../specs/2026-12-23-uygulama-postgres-design.md), bölüm 7 (K-171).
Kurallar PR 3 ile aynı. Yürütücü değişmez (2991/2991).

## Tasarıma eklenen kararlar

1. **Ad değiştirme tek işlemdedir.** `app → app_old` ve `app_new → app` aynı transaction'da: ya ikisi ya hiçbiri. Önce
   "yeni bağlantı kabul etme" denmez; tam o anda ölen bir iş uygulamayı kendi verisinden kilitlerdi. Bunun yerine
   bağlantılar kesilip değiştirme denenir, araya bağlantı girerse birkaç kez yinelenir.
2. **Sıra: yükle, yedekle, değiştir.** Üç ayrı iş (incelemeden sonra değişti, gerekçe K-171). Yedek seçilen yedeği budamaz. Yedek işine korunacak ad verilir; o sırada sekiz yedek olabilir.
3. **Yedeğin özeti kayıttakiyle karşılaştırılır.** Tutmazsa hiçbir şey değişmeden durulur.
4. **`db restore` onay ister** (CLI'da tehlikeli sınıf): bugünkü veri yerine yedekteki gelir.
5. **`db upgrade` geri dönebilir.** Yeni imaj derlenir, yedek alınır, konteyner yeni imajla kurulur, giriş denenir. Giriş
   olmazsa eski commit'in imajıyla yeniden kurulur. Ana sürümü farklı bir imaj veri
   dizinini açmayı kendisi reddeder; sonuç yine eskiye dönüştür.
6. **Onarım yeni komut getirmez.** İmaj ve konteyner birlikte kaybolduysa `db upgrade` imajı yeniden derler. `DATABASE_URL`
   silinmişse `db create` onu yeniden ekler; kullanıcının kendi koyduğu değerin üstüne yazmaz.

## İnceleme odağı

1. İş her adımda öldürülünce: uygulama ya eski ya yeni veriyle açılır, ikisinin arası olmaz.
2. Yedekteki düşman nesneler (tetikleyici, işlev, uzantı) süper kullanıcı olarak çalışmaz.
3. Uygulama geri yükleme sırasında bağlanmayı sürdürürse ad değiştirme yine biter ya da veri değişmeden vazgeçer.
4. Disk yetmezse çalışan veritabanı etkilenmez.
5. Yama yarıda kesilirse kayıt ile çalışan imaj ayrı düşmez.

## Görevler

- [ ] **1. Geri yükleme işi (imaj):** `KADRAN_DB_MODE=restore`; ad, özet ve boş disk denetimi; yarım `app_new`'i ve önceki
      `app_old`'u kaldırma; `app` rolüyle `pg_restore --exit-on-error --no-owner --no-acl`; ad değiştirme. Denetim gerçek Docker'da:
      aynı özet, bozuk yedek, her adımda `SIGKILL`, bağlı istemci varken, düşman nesne.
- [ ] **2. `dbsetup.Restore`:** uygulama kilidi, iş kilidi, önce korumalı yedek, sonra iş. Yedek yoksa ya da veritabanı
      `ready` değilse ret.
- [ ] **3. `dbsetup.Upgrade`:** karar 5 ve 6; kayıttaki commit yalnız giriş kanıtlanınca kalıcı olur.
- [ ] **4. `db create`:** hazır veritabanında eksik `DATABASE_URL`'i geri ekler.
- [ ] **5. API, CLI, masaüstü metni:** `RestoreDatabase`, `UpgradeDatabase` (akış); dağıtım anahtarı çağıramaz.
- [ ] **6. Uçtan uca:** veri → yedek → değişiklik → geri yükleme → eski veri; bozuk veritabanı → yedeksiz silme → kurulum →
      eski yedek; yama; mutantlar, `-race`, lint, bağımsız inceleme, K-171, CHANGELOG, PR. Birleştirme kullanıcıya sorulur.
