package guardstatus

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestReadClosed(t *testing.T) {
	now := time.Unix(1700000000, 0)
	path := filepath.Join(t.TempDir(), "closed")
	if got := ReadClosed(path, now); got.CheckedUnix != 0 {
		t.Errorf("dosya yok: %+v", got)
	}
	var names []string
	var many []Port
	for i := 1; i <= 64; i++ {
		names, many = append(names, fmt.Sprintf("tcp/%d", 65000+i)), append(many, Port{"tcp", 65000 + i})
	}
	full := "v1 1700000000 blocked=" + strings.Join(names, ",")
	for text, want := range map[string]Closed{
		"v1 1700000000 blocked=-\n":               {CheckedUnix: 1700000000},
		"v1 1699997600 blocked=tcp/3306,udp/53\n": {1699997600, []Port{{"tcp", 3306}, {"udp", 53}}},
		full + "\n":                                                 {1700000000, many},
		full + " more=1\n":                                          {1700000000, many},
		"v1 1699997599 blocked=tcp/3306\n":                          {},
		"v1 1700000031 blocked=tcp/3306\n":                          {},
		"v2 1700000000 blocked=tcp/3306\n":                          {},
		"v1 1700000000 blocked=tcp/3306":                            {},
		"v1 1700000000 blocked=\n":                                  {},
		"v1 1700000000 ports=tcp/3306\n":                            {},
		"v1 1700000000 blocked=tcp/0\n":                             {},
		"v1 1700000000 blocked=udp/53,tcp/3306\n":                   {},
		"v1 1700000000 blocked=tcp/3306 more=1\n":                   {},
		"v1 1700000000 blocked=tcp/3306 more=2\n":                   {},
		"v1 1700000000 blocked=tcp/3306\ntcp/80\n":                  {},
		full + ",tcp/65100\n":                                       {},
		"v1 1700000000 blocked=" + strings.Repeat("x", 1100) + "\n": {},
		"":   {},
		"\n": {},
	} {
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		if got := ReadClosed(path, now); !reflect.DeepEqual(got, want) {
			t.Errorf("%.80q: %+v, beklenen %+v", text, got, want)
		}
	}
}
