// Package client, iş istasyonundan kadrand'ye bağlanmayı sağlar.
//
// İki taşıma desteklenir:
//
//   - SSH: `ssh -T kadran-client@host` alt süreç olarak çalıştırılır ve
//     borularının üzerinden gRPC konuşulur. Sunucuda sshd bu boruları
//     zorlanmış komuta (kadran-connect) bağlar.
//   - Yerel unix soketi: sunucunun kendisinde çalışırken kullanılır.
//
// Hiçbir durumda ağ portu açılmaz.
package client

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	"github.com/erkanrzgc/kadran/internal/connproto"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/version"
)

// DefaultSSHUser, bootstrap'in oluşturduğu yetkisiz istemci kullanıcısıdır.
const DefaultSSHUser = "kadran-client"

// legacySSHUser, v0.4.0'dan önceki adı; göç (K-136) onu DefaultSSHUser yaptı.
const legacySSHUser = "panely-client"

// DefaultSocketPath, sunucudaki api soketidir.
const DefaultSocketPath = "/run/kadran/api.sock"

// sshExitGrace, bağlantı kapandıktan sonra ssh alt sürecinin kendiliğinden
// çıkması için tanınan süre. Dolarsa süreç öldürülür; asılı bir süreç
// bırakmak sızıntıdır.
const sshExitGrace = 5 * time.Second

// Target, bağlanılacak hedefi tanımlar.
type Target struct {
	// SocketPath doluysa yerel unix soketi kullanılır.
	SocketPath string

	// SSHUser/SSHHost doluysa SSH taşıması kullanılır.
	SSHUser string
	SSHHost string
	SSHPort int
}

// IsLocal, hedefin yerel soket olup olmadığını söyler.
func (t Target) IsLocal() bool { return t.SocketPath != "" }

// String, hedefi insan tarafından okunabilir biçimde döndürür.
func (t Target) String() string {
	if t.IsLocal() {
		return "unix:" + t.SocketPath
	}
	if t.SSHPort != 0 && t.SSHPort != 22 {
		host := t.SSHHost
		// Port varken IPv6 köşeli paranteze alınmalı; yoksa üretilen dize
		// ParseTarget tarafından geri okunamaz.
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
		return fmt.Sprintf("%s@%s:%d", t.SSHUser, host, t.SSHPort)
	}
	return t.SSHUser + "@" + t.SSHHost
}

// ParseTarget, komut satırından gelen hedef dizesini çözümler.
//
// Kabul edilen biçimler:
//
//	/run/kadran/api.sock        → yerel soket (mutlak yol)
//	unix:///run/kadran/api.sock → yerel soket (açık)
//	kullanici@sunucu            → SSH
//	kullanici@sunucu:2222       → SSH, özel port
//	sunucu                      → SSH, varsayılan kullanıcı
//
// Boş dize yerel varsayılan sokete çözümlenir; sunucuda `kadran status`
// yazmak yeterli olsun diye.
func ParseTarget(s string) (Target, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Target{SocketPath: DefaultSocketPath}, nil
	}

	if path, ok := strings.CutPrefix(s, "unix://"); ok {
		if path == "" {
			return Target{}, errors.New("client: unix:// target has no path")
		}
		return Target{SocketPath: path}, nil
	}

	// Mutlak yol (POSIX veya Windows) yerel soket sayılır.
	if strings.HasPrefix(s, "/") || strings.HasPrefix(s, `\`) {
		return Target{SocketPath: s}, nil
	}

	user := DefaultSSHUser
	host := s
	if u, h, ok := strings.Cut(s, "@"); ok {
		if u == "" {
			return Target{}, errors.New("client: empty user name in target")
		}
		user, host = u, h
	}

	host, port, err := splitHostPort(host)
	if err != nil {
		return Target{}, err
	}
	if host == "" {
		return Target{}, errors.New("client: empty host name in target")
	}
	if err := rejectOptionLike(user, host); err != nil {
		return Target{}, err
	}
	// v0.4.0'dan önceki istemci kullanıcısı. ssh'a gitseydi sebebini
	// söylemeyen bir "Permission denied" görülürdü (K-136).
	if user == legacySSHUser {
		return Target{}, fmt.Errorf(
			"client: since v0.4.0 the client user is %s: use %s@%s "+
				"(if the server still runs an older version, upgrade it first with `kadran bootstrap`)",
			DefaultSSHUser, DefaultSSHUser, s[strings.Index(s, "@")+1:])
	}
	return Target{SSHUser: user, SSHHost: host, SSHPort: port}, nil
}

// rejectOptionLike, `-` ile başlayan kullanıcı/sunucu adlarını reddeder.
//
// # Kabuk yok ama argüman enjeksiyonu var
//
// `ssh` bir kabuk üzerinden çağrılmıyor; argümanlar exec'e dizi olarak
// veriliyor. Bu, kabuk enjeksiyonunu tamamen kapatır — ama BAŞKA bir
// sınıfı açık bırakır. `-` ile başlayan bir konumsal argümanı ssh
// SEÇENEK olarak okur, ve `-oProxyCommand=<komut>` keyfî YEREL komut
// çalıştırır.
//
// Somut olarak: `strings.Cut(s, "@")` ilk @'te böldüğü için
// `-oProxyCommand=touch /tmp/pwned@sunucu` girdisinde kullanıcı adı
// saldırganın denetimine geçiyordu ve birleştirilen argüman `-` ile
// başlıyordu.
//
// Hedef dizesi yalnızca komut satırından gelmiyor: sidecar hedefleri
// GUI profillerinden alıyor. Yani "kullanıcı kendi ayağına sıkar"
// savunması geçerli değil.
//
// Neden `--` ile ayırmak yerine reddetmek? `--` desteği OpenSSH
// sürümüne göre değişir; taşınabilir ve kesin olan, girdiyi kaynağında
// reddetmektir. Meşru hiçbir kullanıcı veya sunucu adı `-` ile başlamaz.
func rejectOptionLike(user, host string) error {
	if strings.HasPrefix(user, "-") {
		return fmt.Errorf(
			"client: user name cannot start with `-` (%q) — "+
				"ssh would read it as an option", user)
	}
	if strings.HasPrefix(host, "-") {
		return fmt.Errorf(
			"client: host name cannot start with `-` (%q) — "+
				"ssh would read it as an option", host)
	}
	return nil
}

// splitHostPort, sunucu adını ve varsa portu ayırır.
//
// # IPv6 neden özel?
//
// Çıplak bir IPv6 adresi zaten iki nokta üst üste içerir (2001:db8::1).
// Naif bir "ilk iki noktadan böl" yaklaşımı bunu host=2001, port=db8::1
// diye ayırır. Ayrım kuralı standart URL semantiğiyle aynıdır:
//
//   - Köşeli parantezli ([2001:db8::1]:2222) → port olabilir
//   - Birden fazla iki nokta, parantezsiz → çıplak IPv6, port yok
//   - Tek iki nokta → sunucu:port
func splitHostPort(s string) (host string, port int, err error) {
	if strings.HasPrefix(s, "[") {
		closing := strings.LastIndex(s, "]")
		if closing < 0 {
			return "", 0, fmt.Errorf("client: unclosed square bracket: %q", s)
		}
		host = s[1:closing]
		rest := s[closing+1:]
		if rest == "" {
			return host, 0, nil
		}
		p, ok := strings.CutPrefix(rest, ":")
		if !ok {
			return "", 0, fmt.Errorf("client: unexpected text after the square bracket: %q", rest)
		}
		port, err = parsePort(p)
		return host, port, err
	}

	if strings.Count(s, ":") > 1 {
		// Çıplak IPv6. Port belirtmek için köşeli parantez gerekir.
		return s, 0, nil
	}

	h, p, ok := strings.Cut(s, ":")
	if !ok {
		return s, 0, nil
	}
	port, err = parsePort(p)
	return h, port, err
}

func parsePort(s string) (int, error) {
	port, err := strconv.Atoi(s)
	if err != nil || port <= 0 || port > 65535 {
		return 0, fmt.Errorf("client: invalid port: %q", s)
	}
	return port, nil
}

// Client, kadrand'ye bağlı bir istemcidir.
type Client struct {
	conn   *grpc.ClientConn
	rpc    kadranv1.KadranServiceClient
	target Target

	mu      sync.Mutex
	session string // TOTP oturum jetonu; boşsa metadata eklenmez

	// owner doluysa bu bir paylaşılan tutamaçtır (Shared): bağlantı ve oturum
	// sahibe aittir, Close hiçbir şey yapmaz.
	owner *Client
}

// Dial, hedefe bağlanır.
//
// Bağlantı tembeldir: gerçek bağlantı ilk RPC'de kurulur. Bu kasıtlıdır —
// SSH alt sürecini ancak gerçekten ihtiyaç duyulduğunda başlatmak, `kadran
// --help` gibi komutların sunucuya dokunmamasını sağlar.
func Dial(target Target) (*Client, error) {
	return DialWith(target, DialOptions{})
}

// DialOptions, bağlantı kurmanın seçenekleri.
type DialOptions struct {
	// HideConsole, Windows'ta ssh alt sürecine konsol penceresi açtırmaz.
	// Konsolu olmayan masaüstü uygulaması (Wails, K-165) için: orada her
	// sunucu bağlantısı açık kalan bir konsol penceresi olurdu. CLI'da ssh
	// kullanıcının konsolunu paylaşır; orada kapalı kalır.
	HideConsole bool
}

// DialWith, Dial'ın seçenekli hâli.
func DialWith(target Target, opts DialOptions) (*Client, error) {
	dialer, err := dialerFor(target, opts)
	if err != nil {
		return nil, err
	}
	return dialWith(target, dialer)
}

// DialWithDialer, verilen bağlantı kurucuyla bir istemci kurar. Yalnız testler
// ve masaüstü smoke ikilisi içindir; üretim kodu Dial/DialWith kullanır.
func DialWithDialer(target Target, dialer func(context.Context, string) (net.Conn, error)) (*Client, error) {
	return dialWith(target, dialer)
}

// Shared, aynı bağlantıya ikinci bir tutamaç döner. Close hiçbir şey yapmaz;
// SetSession/Session/RPC/Target sahibe gider. Paylaşılan tutamacın Shared
// çağrısı yine aynı sahibi gösterir (zincir yok).
func (c *Client) Shared() *Client {
	owner := c
	if c.owner != nil {
		owner = c.owner
	}
	// rpc/target/conn dialWith sonrası değişmez; kopyalamak, c.rpc'yi doğrudan
	// kullanan metotların (CheckProtocol...) tutamaçta da çalışmasını sağlar.
	return &Client{owner: owner, conn: owner.conn, rpc: owner.rpc, target: owner.target}
}

// dialWith, verilen bağlantı kurucuyla bir istemci kurar. Önleyiciler
// SetSession'la ayarlanan jetonu her çağrıya ekler.
func dialWith(target Target, dialer func(context.Context, string) (net.Conn, error)) (*Client, error) {
	c := &Client{target: target}
	conn, err := grpc.NewClient("passthrough:///kadran",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(dialer),
		grpc.WithUnaryInterceptor(c.unarySession),
		grpc.WithStreamInterceptor(c.streamSession),
	)
	if err != nil {
		return nil, fmt.Errorf("client: could not connect: %w", err)
	}
	c.conn = conn
	c.rpc = kadranv1.NewKadranServiceClient(conn)
	return c, nil
}

// Close, bağlantıyı ve varsa SSH alt sürecini kapatır.
func (c *Client) Close() error {
	if c.owner != nil {
		return nil
	}
	if c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

// NewWithRPC, hazır bir RPC istemcisini sarar; ağ bağlantısı yoktur. Yalnız
// testler için: CLI testleri sahte bir sunucu arayüzü verir.
func NewWithRPC(rpc kadranv1.KadranServiceClient) *Client { return &Client{rpc: rpc} }

// Target, bağlanılan hedefi döndürür.
func (c *Client) Target() Target {
	if c.owner != nil {
		return c.owner.target
	}
	return c.target
}

// RPC, alt seviye gRPC istemcisini döndürür.
func (c *Client) RPC() kadranv1.KadranServiceClient {
	if c.owner != nil {
		return c.owner.rpc
	}
	return c.rpc
}

// dialerFor, hedefe uygun bağlantı kurucuyu üretir.
//
// # Önsöz asimetrisi — kasıtlı
//
// Yerel yol kimlik önsözünü KENDİ yazar; SSH yolu yazmaz. SSH'ta önsözü
// sunucu tarafında kadran-connect yazıyor (bkz. cmd/kadran-connect).
// Burada da yazmak iki önsöz üretirdi: kadrand ilkini okur, ardından
// HTTP/2 beklediği yerde dört baytlık bir uzunluk artı JSON bulurdu ve
// bağlantı kurulmadan ölürdü.
func dialerFor(t Target, opts DialOptions) (func(context.Context, string) (net.Conn, error), error) {
	if t.IsLocal() {
		return func(ctx context.Context, _ string) (net.Conn, error) {
			return dialLocal(ctx, t.SocketPath)
		}, nil
	}
	if t.SSHHost == "" {
		return nil, errors.New("client: no target given")
	}
	return func(ctx context.Context, _ string) (net.Conn, error) {
		return dialSSHWith(ctx, t, opts)
	}, nil
}

// dialLocal, yerel unix soketine bağlanır ve kimlik önsözünü yazar.
//
// # Önsöz neden burada, Dial() içinde değil?
//
// gRPC bu kurucuyu bağlantı başına çağırır: ilk bağlantıda, ve kopma
// sonrası her yeniden bağlanmada (GOAWAY, geçici hata). Önsözü Dial()
// içinde bir kez yazmak ilk bağlantıda çalışır, sonrakilerin hepsinde
// sessizce bozulurdu.
//
// Bağlantı gRPC'ye teslim edilmeden önce yazıldığı için sıralama garanti
// altındadır; yarış yoktur.
func dialLocal(ctx context.Context, path string) (net.Conn, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", path)
	if err != nil {
		return nil, fmt.Errorf("client: could not connect to the local socket (%s): %w", path, err)
	}

	// Önsöz yazılamazsa bağlantı KAPATILMALIDIR. gRPC kurucuyu yeniden
	// deneyecek; kapatılmayan her başarısız deneme bir dosya tanıtıcısı
	// sızdırır ve sınır yoktur.
	if err := connproto.Write(conn, localIdentity()); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

// localIdentity, yerel soket bağlantısının kimliğidir.
//
// Origin sabittir, parmak izi yoktur ve geçersiz kılacak bir bayrak
// bulunmaz.
//
// # Bu, önsözü uydurulabilir yapmıyor mu?
//
// Hayır — çünkü uydurma zaten mümkündü ve bu kod onu kolaylaştırmıyor.
// Önsözün bütünlüğü "api.sock'a yalnızca kadran-connect yazabilir"
// varsayımına DAYANMAZ; "SSH_USER_AUTH'ı yalnızca sshd ayarlayabilir"
// varsayımına dayanır. İstemci kullanıcısı olarak rastgele kod
// çalıştırabilen biri kadran-connect'i düzmece bir ortamla çağırıp
// istediği kimliği zaten yazdırabilir; yerel yol yeni bir yüzey açmıyor.
//
// Sabit tutmanın nedeni budur: kimlik uydurmak bir sömürü adımı olarak
// kalmalı, hazır bir kod yolu haline gelmemeli.
//
// Rol yönetici: sokete yerelden ulaşabilen, kadran-client grubunda bir
// sunucu kullanıcısıdır. Rolsüz önsözü kadrand reddeder (K-131).
func localIdentity() connproto.Identity {
	return connproto.Identity{Origin: "local", Role: connproto.RoleAdmin}
}

// sshCommand, çalıştırılacak SSH istemcisinin adıdır.
//
// Değişken olmasının tek nedeni testtir: sahte bir `ssh` ile değiştirilip
// istemcinin boruya YAZDIĞI ilk baytlar doğrulanabiliyor. Üretimde asla
// değişmez ve dışarıdan ayarlanamaz.
var sshCommand = "ssh"

// dialSSH, `ssh` alt sürecini başlatır ve borularını net.Conn'a sarar.
//
// Buraya kimlik önsözü YAZILMAZ; sunucuda kadran-connect yazıyor.
// Gerekçe için dialerFor'daki "önsöz asimetrisi" notuna bakın.
func dialSSH(ctx context.Context, t Target) (net.Conn, error) {
	return dialSSHWith(ctx, t, DialOptions{})
}

// dialSSHWith, dialSSH'ın seçenekli hâli.
func dialSSHWith(ctx context.Context, t Target, opts DialOptions) (net.Conn, error) {
	// ParseTarget tek savunma olsaydı, doğrudan kurulan bir Target
	// (diskteki profilden okunan alanlar gibi) korumayı baypas ederdi.
	// Doğrulama argv'nin kurulduğu yerde de duruyor; bkz. rejectOptionLike.
	if err := rejectOptionLike(t.SSHUser, t.SSHHost); err != nil {
		return nil, err
	}

	args := []string{
		"-T", // pty isteme: zorlanmış komut zaten kabuk vermiyor
		// BatchMode: parola sorulmasın. Anahtar çalışmıyorsa sonsuza
		// kadar bir istemde asılı kalmak yerine hemen hata versin.
		"-o", "BatchMode=yes",
		// Bağlantı kurulamıyorsa uzun uzun beklemesin.
		"-o", "ConnectTimeout=10",
	}
	if t.SSHPort != 0 {
		args = append(args, "-p", strconv.Itoa(t.SSHPort))
	}
	args = append(args, t.SSHUser+"@"+t.SSHHost)

	// # Neden CommandContext DEĞİL?
	//
	// Buradaki ctx gRPC'nin BAĞLANTI DENEMESİ bağlamıdır ve gRPC onu el
	// sıkışma biter bitmez iptal eder. `exec.CommandContext` iptalde
	// süreci ÖLDÜRÜR — yani ssh, bağlantı kurulur kurulmaz ölürdü ve
	// istemci şunu görürdü:
	//
	//	error reading server preface: EOF
	//
	// Alt sürecin ömrü BAĞLANTIYA bağlı olmalı, tek bir denemeye değil.
	// Toplanması Close() üzerinden yapılıyor (aşağıdaki cleanup).
	//
	// Yerel yol bu hatadan etkilenmiyordu: unix soketine bağlandıktan
	// sonra bağlamın iptali bağlantıyı etkilemez. Hata bu yüzden ancak
	// gerçek sunucuya SSH ile bağlanınca ortaya çıktı.
	//
	// Bkz. TestSSHProcessSurvivesDialContextCancel.
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("client: cancelled before connecting: %w", err)
	}
	cmd := exec.Command(sshCommand, args...) //nolint:noctx // gerekçe yukarıda
	if opts.HideConsole {
		HideConsole(cmd)
	}
	// ssh ölüp stderr'i açık tutan bir alt süreç bırakırsa (ör.
	// ControlPersist ustası) Wait, stderr kopyasını o süreç bitene kadar
	// bekler; Kill yalnızca doğrudan çocuğa ulaşır. Okuyucu EOF'ta Wait'i
	// beklediği için bu, hızlı bir ssh hatasını uzun bir asılmaya
	// çevirirdi (ölçüldü: 20 sn, TestSSHFailureIsBoundedWhenAChildHoldsStderr).
	cmd.WaitDelay = sshExitGrace

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("client: could not open the ssh stdout pipe: %w", err)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("client: could not open the ssh stdin pipe: %w", err)
	}

	// ssh'ın stderr'i yakalanır: "Permission denied", "Host key
	// verification failed" gibi asıl teşhis oradan gelir. Kullanıcıya
	// "bağlantı kapandı" demek yerine gerçek sebebi göstermek istiyoruz.
	stderr := &syncBuffer{}
	cmd.Stderr = stderr

	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, errors.New("client: `ssh` not found — is the OpenSSH client installed?")
		}
		return nil, fmt.Errorf("client: could not start ssh: %w", err)
	}

	// wait, alt süreci TEK KEZ toplar; hem kapanış hem okuyucu kullanıyor.
	//
	// Süreç artık dial bağlamına bağlı olmadığı için toplanması TAMAMEN
	// buraya kaldı. pipeConn önce yazma ucunu kapatıyor; ssh normalde
	// EOF görüp kendiliğinden çıkar. Çıkmazsa süresiz beklemek her
	// bağlantıda asılı bir süreç bırakırdı — o yüzden süre sınırı var.
	var (
		waitOnce sync.Once
		waitErr  error
	)
	wait := func() error {
		waitOnce.Do(func() {
			bitti := make(chan error, 1)
			go func() { bitti <- cmd.Wait() }()
			select {
			case waitErr = <-bitti:
			case <-time.After(sshExitGrace):
				_ = cmd.Process.Kill()
				waitErr = <-bitti
			}
		})
		return waitErr
	}
	sebep := func() error {
		err := wait()
		if err == nil {
			return nil
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return fmt.Errorf("ssh: %s", strings.TrimPrefix(msg, "ssh: "))
		}
		return fmt.Errorf("ssh exited: %w", err)
	}

	pc := newPipeConn(stdout, stdin, t.String(), sebep)
	// ssh bağlanamazsa stdout hemen kapanır ve gRPC bunu "error reading
	// server preface: EOF" diye raporlardı; asıl sebep (DNS, reddedilen
	// anahtar, DEĞİŞMİŞ host anahtarı) ancak kapanışta okunuyordu ve
	// kullanıcıya hiç ulaşmıyordu (K-120). Okuyucu artık EOF'ta ssh'ın
	// çıkmasını bekleyip onun mesajını döndürüyor. Temiz çıkışta düz EOF.
	pc.onEOF = sebep
	return pc, nil
}

// syncBuffer, alt sürecin stderr'ini eşzamanlı okuma/yazmaya karşı güvenli
// biçimde tutar; yalnız son 64 KiB kalır.
//
// exec paketi stderr'e ayrı bir goroutine'den yazar; cleanup ise başka bir
// goroutine'den okuyabilir. Kilitsiz bir bytes.Buffer burada yarış üretirdi.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	const limit = 64 << 10
	n := len(p)
	p = p[max(0, n-limit):]
	b.buf.Next(max(0, b.buf.Len()+len(p)-limit))
	_, err := b.buf.Write(p)
	return n, err
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// CheckProtocol, sunucuyla sürüm uyumunu doğrular.
//
// Protokol sürümü farklıysa bağlantı reddedilir: uyumsuz sözleşmelerle
// konuşmak, sessizce yanlış davranmaktan iyidir.
func (c *Client) CheckProtocol(ctx context.Context) (*kadranv1.PingResponse, error) {
	resp, err := c.rpc.Ping(ctx, &kadranv1.PingRequest{ClientVersion: version.Version})
	if status.Code(err) == codes.Unimplemented {
		// v0.4.0'dan önceki sunucular `panely.v1` konuşuyor; `kadran.v1`
		// servisini tanımıyorlar ve Ping'e bile cevap veremiyorlar (K-136).
		return nil, fmt.Errorf(
			"the server does not know this client's service: most likely an install "+
				"older than v0.4.0 (named panely). Upgrade the server with this version first: "+
				"kadran bootstrap (the old install is migrated in place). Detail: %w", err)
	}
	if err != nil {
		return nil, err
	}
	if resp.GetProtocolVersion() != version.Protocol {
		return nil, fmt.Errorf(
			"protocol mismatch: client %d, server %d — "+
				"both sides must run binaries from the same version; upgrade the server",
			version.Protocol, resp.GetProtocolVersion())
	}
	return resp, nil
}

// SSHAvailable, `ssh` komutunun bulunup bulunmadığını söyler.
func SSHAvailable() bool {
	_, err := exec.LookPath("ssh")
	return err == nil
}
