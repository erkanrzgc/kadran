package toolrun

import (
	"context"
	"path/filepath"
)

// Start, arka planda bir program bırakıp çıkan aracı (`vynk up`) çalıştırır ve
// onun çıkmasını bekler. Run'dan farkı: aracın bıraktığı süreçler öldürülmez,
// Kadran kapansa da çalışır. Araç bu yüzden silinecek geçici bir dizinde değil
// kendi dizininde başlar. env, süzülmüş ortama eklenir. ctx bitince yalnız
// aracın kendisi sonlandırılır.
func Start(ctx context.Context, path string, env []string, args ...string) error {
	cmd := detached(ctx, path, args)
	if cmd == nil {
		return errStart
	}
	cmd.Dir = filepath.Dir(path)
	cmd.Env = append(environment(), env...)
	return cmd.Run()
}
