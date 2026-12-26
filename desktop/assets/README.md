# Taksimat

Tek çizim kaynağı `scripts/taksimat.py`. Python 3 ve Pillow 12.2.0 ile `desktop` dizininde çalıştırılır. Normal derleme için Python gerekmez.

```powershell
python scripts/taksimat.py
$env:KADRAN_UPDATE_SYSO = "1"
go test ./internal/winres/
Remove-Item Env:KADRAN_UPDATE_SYSO
go test ./internal/winres/
node --test test/packaging-icon.test.ts test/style-rules.test.ts
```

Betik `src/renderer/components/BrandWordmark.tsx` dosyasını da yazar. Kenar çubuğu 13,5 px yükseklikte dolu çizimi kullanır. Bağımsız `assets/taksimat.svg` kendi görüntü alanı genişliğine göre 200 px altında dolu, 200 px itibarıyla kalın (adım 12, çizgi 9,6), 480 px itibarıyla ince (adım 6, çizgi 3,6) çizilir. README bu çizimin sabit renkli iki sürümünü kullanır: `docs/assets/kadran-wordmark.svg` koyu, `kadran-wordmark-dark.svg` açık tema için; ikisini de betik yazar. Harf aralıkları 3, 4, 4, 3, 4 ince adım eklenerek belirlenir.

`kadran-icon.svg` 256 px simgeyi gösterir. Betik her ICO karesini hedefin 16 katında ayrı çizer ve BOX ile hedef boyuta indirir. 16, 24 ve 32 px dolu, 48, 64, 128 ve 256 px çizgilidir. 256 px karenin aynısı `public/kadran-icon.png` dosyasına yazılır. `icon-provenance.json` simge SVG, PNG, ICO ve karelerin SHA-256 özetlerini içerir.

`internal/winres` paketi `kadran.ico` ve `kadran.manifest` dosyalarını `rsrc_windows_amd64.syso` içine gömer. İkisinden biri değiştiğinde yukarıdaki Go adımlarıyla nesneyi yenileyip doğrula.
