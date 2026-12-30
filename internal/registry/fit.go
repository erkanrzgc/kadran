package registry

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Fits, imajın Kadran'ın yetkisiz konteynerinde çalışabileceğini denetler.
// user, kullanıcının verdiği numara; hasVolumes, kalıcı disk istenip istenmediği.
func (i Image) Fits(user string, hasVolumes bool) error {
	if user != "" {
		return nil
	}
	name, _, _ := strings.Cut(i.User, ":")
	number, err := strconv.ParseUint(name, 10, 32)
	switch {
	case name == "" || name == "root" || (err == nil && number == 0):
		return fmt.Errorf("this image runs as root, and Kadran gives containers no root rights — " +
			"if the app can run as an ordinary user, give that user's number (-user 1000); otherwise look for a \"rootless\" or \"unprivileged\" version of the image")
	case err != nil && hasVolumes:
		return fmt.Errorf("this image runs as the user %q, and a persistent disk needs the user's number — "+
			"give it (often -user 1000)", name)
	}
	return nil
}

// Supports, sunucunun işlemcisinin desteklendiğini söyler. Sunucu "x86_64" ya
// da "amd64" diyebilir; boş ad "bilinmiyor" demektir ve engel değildir.
func (i Image) Supports(arch string) bool {
	return arch == "" || slices.Contains(i.Archs, dockerArch(arch))
}

func dockerArch(arch string) string {
	switch arch {
	case "x86_64":
		return "amd64"
	case "aarch64":
		return "arm64"
	}
	return arch
}

// Unkept, imajın kalıcı saydığı ama diske bağlanmamış yollar. mounts bir üst
// dizini bağlıyorsa yol saklanıyor demektir.
func (i Image) Unkept(mounts []string) []string {
	var out []string
	for _, v := range i.Volumes {
		kept := slices.ContainsFunc(mounts, func(m string) bool { return v == m || strings.HasPrefix(v, strings.TrimSuffix(m, "/")+"/") })
		if !kept {
			out = append(out, v)
		}
	}
	return out
}
