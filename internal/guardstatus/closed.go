package guardstatus

import (
	"strings"
	"time"

	"github.com/erkanrzgc/kadran/internal/statusfile"
)

// maxClosed, deploy/ports/kadran-ports.sh'in kayda yazdığı en çok port.
const maxClosed = 64

// Closed, Kadran'ın kapattığı portlar (K-189). CheckedUnix sıfırsa kayıt yok,
// eski ya da okunamadı.
type Closed struct {
	CheckedUnix int64
	Ports       []Port
}

// ReadClosed, "v1 <an> blocked=tcp/3306,udp/53[ more=1]" satırını okur.
func ReadClosed(path string, now time.Time) Closed {
	line, err := statusfile.ReadLine(path, 1024)
	if err != nil {
		return Closed{}
	}
	fields := strings.Split(line, " ")
	more := len(fields) == 4 && fields[3] == "more=1"
	if fields[0] != "v1" || (len(fields) != 3 && !more) {
		return Closed{}
	}
	checked, ok := timestamp(fields[1], now.Add(30*time.Second).Unix())
	if !ok || checked < now.Add(-freshFor).Unix() {
		return Closed{}
	}
	value, ok := strings.CutPrefix(fields[2], "blocked=")
	if !ok {
		return Closed{}
	}
	ports, ok := portList(value, maxClosed)
	if !ok || more && len(ports) != maxClosed {
		return Closed{}
	}
	return Closed{CheckedUnix: checked, Ports: ports}
}
