package deploy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Prober, bir replikanın CEVAP VERDİĞİNİ ölçer.
//
// Konteynerin ÇALIŞTIĞINI ölçmek ayrı bir sorudur ve onu `Lifecycle`
// cevaplıyor. İkisinin farkı Faz 1'in 4. kabul ölçütünün tamamı: bozuk
// bir commit çoğu zaman açılan ama 500 dönen bir uygulama üretir ve
// yalnızca konteyner durumuna bakan bir kapı onu canlıya alır.
type Prober interface {
	Probe(ctx context.Context, ip string, port uint32, path string) error
}

// probeBodyLimit, yanıt gövdesinden okunacak en fazla bayt.
//
// Gövdenin bu kadarı okunur; daha büyük gövde (HTML ana sayfası gibi)
// sağlıksız SAYILMAZ, sınıra ulaşınca okuma durur ve bağlantı kapanır.
// Sınırın altında kesilen ya da takılan gövde ise sağlıksızdır.
const probeBodyLimit = 4 << 10

// DefaultProbeTimeout, tek bir yoklamanın toplam süre sınırı.
//
// Kapı aralığından (DefaultGate.Interval = 2sn) KISA tutuluyor: eşit ya
// da uzun olsaydı her tur yoklama süresi kadar uzar ve toplam süre
// sınırına sığan ölçüm sayısı sessizce düşerdi.
const DefaultProbeTimeout = 1500 * time.Millisecond

// HTTPProber, iç ağdaki konteynere düz HTTP isteği atar.
type HTTPProber struct{ client *http.Client }

// NewHTTPProber, tek atımlık bir sağlık yoklayıcısı kurar.
//
// ── Yönlendirme İZLENMİYOR ──────────────────────────────────────────
//
// İzlenseydi, dağıtılan uygulama 302 döndürerek kadrand'ye istediği
// adrese istek attırabilirdi: kontrol düzlemi, iş yükünün seçtiği bir
// hedefe bağlanan bir araca dönüşürdü. Birimdeki `IPAddressAllow` bunu
// ikinci katmanda da kapatıyor, ama savunma burada başlıyor.
//
// ⚠ `Timeout` GÖVDEYİ de kapsıyor (K-053'ün konusu). Sağlık yanıtları
// küçük olduğu ve gövde sınırlı okunduğu için burada doğru davranış bu:
// yanıt başlığını gönderip gövdeyi sürüncemede bırakan bir uygulama da
// sağlıksızdır.
func NewHTTPProber(timeout time.Duration) *HTTPProber {
	return &HTTPProber{client: &http.Client{
		Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{
			// Yoklamalar seyrek ve kısa ömürlü; bağlantı havuzunu
			// büyütmenin anlamı yok. Konteyner öldüğünde havuzda kalan
			// ölü bir bağlantı, bir sonraki yoklamayı yanıltabilirdi.
			DisableKeepAlives:     true,
			DisableCompression:    true,
			ResponseHeaderTimeout: timeout,
		},
	}}
}

// Probe, tek bir replikanın sağlık yolunu yoklar.
//
// Sağlıklı = durum kodu 400'ün ALTINDA. 3xx dahil: bir uygulamanın kökten
// başka bir yola yönlendirmesi olağan ve o yanıtı verebiliyor olması,
// uygulamanın ayakta olduğunu kanıtlar.
//
// 404 SAĞLIKSIZ sayılıyor. Konteyner ayakta ve cevap veriyor olabilir ama
// sağlık yolunun bulunamaması, uygulamanın beklenen şeyi servis etmediğinin
// en yaygın belirtisi.
func (p *HTTPProber) Probe(ctx context.Context, ip string, port uint32, path string) error {
	if path == "" {
		return errors.New("health path is empty")
	}

	// URL bir YAPIDAN kuruluyor, dize birleştirmesinden değil: konak
	// alanı ayrı bir alan olduğu için hiçbir yol değeri hedefi
	// kaydıramaz.
	name, query, _ := strings.Cut(path, "?")
	u := url.URL{
		Scheme: "http",
		Host:   net.JoinHostPort(ip, strconv.FormatUint(uint64(port), 10)),
		Path:   name,
		// Path içinde kalsaydı "?" %3F olur, sorgu sunucuya hiç gitmezdi.
		RawQuery: query,
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return fmt.Errorf("could not build the health request: %w", err)
	}

	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("health probe failed (%s): %w", u.Host, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= http.StatusBadRequest {
		return fmt.Errorf("health probe returned %d (%s%s)", resp.StatusCode, u.Host, path)
	}
	// En fazla probeBodyLimit bayt okunur. Sınıra HATASIZ ulaşan gövde
	// sağlıklıdır (ör. 4 KB'tan büyük bir HTML ana sayfası): kalanı
	// okunmadan bağlantı kapanır, sınırsız boşaltma yok. Başarısızlık
	// yalnız okuma hatası, takılma (istemci zaman aşımı) ya da sınırın
	// ALTINDA, Content-Length dolmadan kesilen gövdedir; net/http bunu
	// io.ErrUnexpectedEOF olarak döndürür.
	if _, err := io.Copy(io.Discard, io.LimitReader(resp.Body, probeBodyLimit)); err != nil {
		return fmt.Errorf("health response body failed (%s): %w", u.Host, err)
	}
	return nil
}
