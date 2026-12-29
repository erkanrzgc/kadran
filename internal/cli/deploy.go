package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/erkanrzgc/kadran/internal/gitref"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

// runDeploy, bir commit'i derler, ayağa kaldırır ve trafiği ona çevirir.
//
// ⚠ Yorumun eski hâli "bu dilimde dağıtım TRAFİK TAŞIMAZ" diyordu; dilim
// 4b'den beri YANLIŞ. Blue-green geçişi bağlandı: kapı → aktif sürüm →
// ters vekil → boşaltma. Ayrıntı internal/deploy/rollout.go'da.
func (c *cli) runDeploy(ctx context.Context, args []string) int {
	fs, o := c.deployFlags()
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		return c.argCountError("usage: kadran deploy [-commit sha | -branch branch | -digest sha256:…] " +
			"<app> [target] — options go BEFORE the app name")
	}
	appID, target := fs.Arg(0), fs.Arg(1)

	if *o.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, *o.timeout)
		defer cancel()
	}

	conn, _, err := c.connect(ctx, target)
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = conn.Close() }()

	req, label, err := c.deployRequest(ctx, conn.RPC(), appID, o)
	if err != nil {
		return c.fail(err)
	}

	stream, err := conn.RPC().Deploy(ctx, req)
	if err != nil {
		return c.fail(fmt.Errorf("could not start the deploy: %w", err))
	}
	return c.consumeDeployOf(stream, label)
}

// deployOpts, `deploy` komutunun bayrak değerleri.
type deployOpts struct {
	commit  *string
	branch  *string
	digest  *string
	timeout *time.Duration
}

// deployFlags, `deploy` için bayrak kümesini kurar; çalıştırma ve Inspect aynı kurucuyu kullanır.
func (c *cli) deployFlags() (*flag.FlagSet, *deployOpts) {
	fs := c.newFlagSet("deploy")
	commit := fs.String("commit", "", "commit to build (full 40-character sha); if empty the branch is resolved")
	branch := fs.String("branch", "", "branch to resolve; if empty, the app's default branch")
	digest := fs.String("digest", "", "for apps that run a ready-made image: the exact version (sha256:…); if empty the image's tag is resolved")
	// ── ⚠ Varsayılan sınır YOK ve bu KASITLI ────────────────────────
	//
	// Diğer komutlar defaultTimeout (30 sn) kullanıyor. Derleme onlardan
	// farklı: dakikalarca sürebilir ve sabit bir sınır, tam da uzun
	// derlemeleri imkânsız kılar. Aynı hata bu projede bir kez ölçüldü —
	// 75 saniyelik bir derleme, 60 saniyelik bir istemci sınırı yüzünden
	// ölüyordu (docs/decisions.md K-044). Aynı tuzak burada, istemci
	// katmanında ÜÇÜNCÜ kez kurulabilirdi.
	//
	// Sınırsız bırakmak sorumsuzluk değil: bağlantı kurma aşamasının
	// kendi sınırı var (ssh ConnectTimeout=10 sn) ve komut SIGINT'e
	// duyarlı — Ctrl-C akışı iptal eder, sunucu tarafı sürümü mühürler.
	timeout := fs.Duration("timeout", 0, "overall time limit (0 = none; builds can take long)")
	return fs, &deployOpts{commit: commit, branch: branch, digest: digest, timeout: timeout}
}

// consumeDeploy, dağıtım akışını tüketir ve çıkış kodunu belirler.
//
// ── Başarı ölçütü: DeploySucceeded GÖRÜLDÜ MÜ ──────────────────────
//
// "Akış hatasız bitti" YETMEZ. Sunucu başarıyı yalnızca son mesajla
// bildirir (K-042'nin bu katmandaki karşılığı); hata yokluğuna bakan bir
// istemci, sunucu tarafında sessizce değişen bir davranışı fark etmezdi.
// Bayrak burada, istemcide de ayrıca denetleniyor: iki uç aynı ölçütü
// kullanmazsa "başarılı" kelimesinin anlamı ikisinde ayrışır.
func (c *cli) consumeDeploy(stream kadranv1.KadranService_DeployClient) int {
	return c.consumeDeployOf(stream, "")
}

// consumeDeployOf, imajdan dağıtımda commit yerine label'ı gösterir: o sürümün
// commit alanı depodaki bir commit değildir.
func (c *cli) consumeDeployOf(stream kadranv1.KadranService_DeployClient, label string) int {
	if err := c.readDeployment(stream, label); err != nil {
		return c.fail(err)
	}
	return ExitOK
}

func (c *cli) readDeployment(stream kadranv1.KadranService_DeployClient, label string) error {
	var (
		releaseID string
		succeeded *kadranv1.DeploySucceeded
	)

	for {
		msg, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil && succeeded != nil {
			// Sürüm yayında; ardından düşen dağıtım sonrası komut ya da kayıttır.
			c.printLive(succeeded)
			return err
		}
		if err != nil {
			if releaseID != "" {
				fmt.Fprintf(c.stderr, "\nRelease %s failed.\n", releaseID)
			}
			return fmt.Errorf("deploy failed: %w", err)
		}

		switch {
		case msg.GetAccepted() != nil:
			acc := msg.GetAccepted()
			releaseID = acc.GetReleaseId()
			what := label
			if what == "" {
				what = "commit " + shortSHA(acc.GetCommitSha())
			}
			fmt.Fprintf(c.stderr, "Release %s · %s · build starting…\n\n", releaseID, what)

		case msg.GetOutput() != nil:
			// İki derleme akışı da ilerleme bilgisidir. stdout borulandığında
			// makine okunabilir çıktıyı bozmamak için stderr'e gider.
			_, _ = c.stderr.Write(msg.GetOutput().GetData())

		case msg.GetSucceeded() != nil:
			succeeded = msg.GetSucceeded()
		}
	}

	if succeeded == nil {
		return errors.New(
			"the deploy ended without reporting success — there is NO PROOF an image was built")
	}

	c.printLive(succeeded)
	return nil
}

func (c *cli) printLive(done *kadranv1.DeploySucceeded) {
	fmt.Fprintf(c.stdout, "\nRelease %s is live · image %s\n", done.GetReleaseId(), shortImage(done.GetImageId()))
}

// printDeployCommands, istenen dağıtım komutlarını gösterir (K-201).
func (c *cli) printDeployCommands(s *kadranv1.AppSpec, pre, post bool) {
	if pre {
		fmt.Fprintf(c.stdout, "  Before deploy: %s\n", orNone(s.GetPreDeploy()))
	}
	if post {
		fmt.Fprintf(c.stdout, "  After deploy : %s\n", orNone(s.GetPostDeploy()))
	}
}

// wanted, istekte verilen değeri, verilmediyse now'ı döndürür.
func wanted(asked *string, now string) string {
	if asked == nil {
		return now
	}
	return *asked
}

// resolveCommit, dağıtılacak commit'i belirler; ilerleme satırı stderr'e
// gider. Kural ve gerekçe internal/gitref'te (masaüstü de onu kullanır).
func (c *cli) resolveCommit(
	ctx context.Context, rpc kadranv1.KadranServiceClient,
	appID, commit, branch string,
) (string, error) {
	return gitref.ResolveCommit(ctx, rpc, appID, commit, branch, c.stderr)
}
