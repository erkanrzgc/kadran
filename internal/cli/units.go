package cli

import (
	"errors"
	"flag"
	"fmt"
	"strconv"
	"strings"
)

// ── Boyut ayrıştırma ─────────────────────────────────────────────────

// sizeUnits, İKİLİ öneklerdir (Ki = 1024), ondalık değil.
//
// Bellek limiti cgroups'a bayt olarak gider ve orada "512M" her zaman
// 512 MiB anlamına gelir. Ondalık yorumlamak (512 × 10⁶) limiti sessizce
// %5 küçültürdü — ve bir bellek limitindeki %5, OOM ile çalışan bir
// konteyner arasındaki fark olabilir.
var sizeUnits = []struct {
	suffix string
	mult   uint64
}{
	{"Gi", 1 << 30},
	{"Mi", 1 << 20},
	{"Ki", 1 << 10},
	{"G", 1 << 30},
	{"M", 1 << 20},
	{"K", 1 << 10},
	{"B", 1},
}

// parseSize, "512Mi" gibi bir boyutu bayta çevirir.
func parseSize(s string) (uint64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("size cannot be empty")
	}

	for _, u := range sizeUnits {
		digits, ok := strings.CutSuffix(s, u.suffix)
		if !ok {
			continue
		}
		n, err := strconv.ParseUint(strings.TrimSpace(digits), 10, 64)
		if err != nil {
			return 0, fmt.Errorf("could not parse size (%q)", s)
		}
		if n == 0 {
			return 0, fmt.Errorf("size cannot be zero (%q) — there are no unlimited containers", s)
		}
		// Taşma denetimi: 4Ei üstü değerler sessizce sarmalanırdı ve
		// "çok büyük limit" bir anda "çok küçük limit" olurdu.
		if n > ^uint64(0)/u.mult {
			return 0, fmt.Errorf("size too large (%q)", s)
		}
		return n * u.mult, nil
	}

	// Soneksiz değer ham bayt sayılır.
	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("could not parse size (%q) — e.g. 512Mi, 2Gi, 1073741824", s)
	}
	if n == 0 {
		return 0, fmt.Errorf("size cannot be zero — there are no unlimited containers")
	}
	return n, nil
}

// formatSize, baytı okunabilir bir ikili boyuta çevirir.
func formatSize(b uint64) string {
	switch {
	case b >= 1<<30 && b%(1<<30) == 0:
		return strconv.FormatUint(b>>30, 10) + "Gi"
	case b >= 1<<20 && b%(1<<20) == 0:
		return strconv.FormatUint(b>>20, 10) + "Mi"
	case b >= 1<<10 && b%(1<<10) == 0:
		return strconv.FormatUint(b>>10, 10) + "Ki"
	default:
		return strconv.FormatUint(b, 10) + "B"
	}
}

// ── Tekrarlanabilir ANAHTAR=DEĞER bayrağı ────────────────────────────

// flag, Set hata döndürürse ham argümanı da basar. Bu yüzden -env
// girdilerini Parse sonrasında doğrularız.
func envFlag(fs *flag.FlagSet, extra string) *[]string {
	var entries []string
	fs.Func("env", "Set KEY=VALUE (repeatable). In the CLI, KEY alone reads the process environment. Unset is an error, empty is allowed. "+
		"Sealed at rest, but the running container gets a plain variable visible in docker inspect."+extra, func(v string) error {
		entries = append(entries, v)
		return nil
	})
	return &entries
}

func (c *cli) resolveEnv(entries []string) (map[string]string, error) {
	values := make(map[string]string, len(entries))
	var lookups []string
	for _, entry := range entries {
		key, value, explicit := strings.Cut(entry, "=")
		if key == "" {
			return nil, errors.New("-env: empty key")
		}
		if _, dup := values[key]; dup {
			return nil, fmt.Errorf("%q given more than once", key)
		}
		if !explicit {
			if c.lookupEnv == nil {
				return nil, errors.New("-env KEY is only available in the CLI. Use -env KEY=VALUE in the console")
			}
			lookups = append(lookups, key)
		}
		values[key] = value
	}
	for _, key := range lookups {
		value, ok := c.lookupEnv(key)
		if !ok {
			return nil, fmt.Errorf("environment variable %s is not set", key)
		}
		values[key] = value
	}
	return values, nil
}

// Sunucu normalde yalnız adları döndürür. JSON çıktısında da bunu koru.
func hideEnvValues(values map[string]string) {
	for key := range values {
		values[key] = ""
	}
}

type stringMap map[string]string

func (m stringMap) String() string {
	if len(m) == 0 {
		return ""
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return strings.Join(keys, ",")
}

func (m stringMap) Set(v string) error {
	k, val, ok := strings.Cut(v, "=")
	if !ok || k == "" {
		return fmt.Errorf("expected KEY=VALUE (%q)", v)
	}
	if _, dup := m[k]; dup {
		// Sessizce üzerine yazmak, iki kez verilen bir argümanın hangi
		// değerinin geçerli olduğunu belirsiz bırakırdı.
		return fmt.Errorf("%q given more than once", k)
	}
	m[k] = val
	return nil
}

// stringMapFlag, tekrarlanabilir bir ANAHTAR=DEĞER bayrağı tanımlar.
func (c *cli) stringMapFlag(fs *flag.FlagSet, name, usage string) *map[string]string {
	m := stringMap{}
	fs.Var(m, name, usage)
	out := map[string]string(m)
	return &out
}

// stringSlice, tekrarlanabilir düz bir bayrağın değerleridir.
//
// stringMap'in ikizi ama DEĞERSİZ: `-env-rm KEY` yalnızca bir ad taşır.
// stringMap'i "KEY=" ile kullanmak mümkündü ama o sözdizimi "boş değere
// ayarla" anlamına geliyor — kullanıcıya iki farklı işi aynı yazımla
// yaptırmak, ikisinin karıştırılmasını kaçınılmaz kılardı.
type stringSlice struct {
	vals *[]string
}

func (s stringSlice) String() string {
	if s.vals == nil {
		return ""
	}
	return strings.Join(*s.vals, ",")
}

func (s stringSlice) Set(v string) error {
	if v == "" {
		return errors.New("empty key")
	}
	for _, existing := range *s.vals {
		if existing == v {
			// stringMap ile aynı kural: sessizce yutmak, kullanıcının
			// yazdığı bir şeyin yok sayıldığını gizler.
			return fmt.Errorf("%q given more than once", v)
		}
	}
	*s.vals = append(*s.vals, v)
	return nil
}

// stringSliceFlag, tekrarlanabilir bir ad bayrağı tanımlar.
func (c *cli) stringSliceFlag(fs *flag.FlagSet, name, usage string) *[]string {
	vals := []string{}
	fs.Var(stringSlice{vals: &vals}, name, usage)
	return &vals
}
