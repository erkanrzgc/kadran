package dbsetup

import (
	"bufio"
	"encoding/binary"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

// message, bir sunucu iletisi kurar.
func message(kind byte, body string) string {
	head := binary.BigEndian.AppendUint32([]byte{kind}, uint32(4+len(body)))
	return string(head) + body
}

// answering, bağlanana başlangıç iletisini okuyup answer'ı yollayan sunucu.
func answering(t *testing.T, answer string) string {
	return serving(t, answer, func(conn net.Conn) {
		var size [4]byte
		_, _ = io.ReadFull(conn, size[:])
		_, _ = io.CopyN(io.Discard, conn, int64(binary.BigEndian.Uint32(size[:]))-4)
	})
}

// answeringLine, tek satırlık bir isteği okuyup answer'ı yollayan sunucu.
func answeringLine(t *testing.T, answer string) string {
	return serving(t, answer, func(conn net.Conn) { _, _ = bufio.NewReader(conn).ReadString('\n') })
}

func serving(t *testing.T, answer string, readRequest func(net.Conn)) string {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			readRequest(conn)
			_, _ = io.WriteString(conn, answer)
			_ = conn.Close()
		}
	}()
	return l.Addr().String()
}

func TestProbe(t *testing.T) {
	sasl := "\x00\x00\x00\x0aSCRAM-SHA-256\x00\x00"
	for name, tc := range map[string]struct {
		answer string
		want   State
	}{
		"parola soruyor":       {message('R', sasl), Accepting},
		"parola sormuyor":      {message('R', "\x00\x00\x00\x00"), Silent},
		"açılıyor":             {message('E', "SFATAL\x00VFATAL\x00C57P03\x00Mstarting up\x00\x00"), Starting},
		"bağlantı dolu":        {message('E', "SFATAL\x00C53300\x00Mtoo many\x00\x00"), Accepting},
		"başka hata":           {message('E', "SFATAL\x00C28000\x00MC57P03\x00\x00"), Silent},
		"yanıtsız kapanış":     {"", Silent},
		"yarım yanıt":          {message('R', sasl)[:8], Silent},
		"HTTP sunucusu":        {"HTTP/1.1 400 Bad Request\r\n\r\n", Silent},
		"dev uzunluk":          {"R\xff\xff\xff\xff", Silent},
		"uzunluk dörtten kısa": {"R\x00\x00\x00\x01", Silent},
	} {
		t.Run(name, func(t *testing.T) {
			if got, why := probe(t.Context(), answering(t, tc.answer)); got != tc.want {
				t.Errorf("durum %d (%s), %d bekleniyordu", got, why, tc.want)
			}
		})
	}
}

// Bağlantıyı alıp susan bir sunucu gözetmeni tutmamalı.
func TestProbeGivesUpOnAHungServer(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	began := time.Now()
	got, _ := probe(t.Context(), l.Addr().String())
	if took := time.Since(began); got != Silent || took > 2*probeTimeout {
		t.Errorf("durum %d, süre %s", got, took)
	}
}

// TestProbeRealPostgres'i scripts/check-postgres-image.sh gerçek imajla koşar.
func TestProbeRealPostgres(t *testing.T) {
	addr := os.Getenv("KADRAN_PG_ADDR")
	if addr == "" {
		t.Skip("KADRAN_PG_ADDR yok: scripts/check-postgres-image.sh koşar")
	}
	for range 20 {
		if got, why := probe(t.Context(), addr); got != Accepting || why != "" {
			t.Fatalf("durum %d (%s), parola sorusu bekleniyordu", got, why)
		}
	}
	if os.Getenv("KADRAN_PG_FILL") == "" {
		return
	}
	// Bağlantılar açık tutularak sınır dolduruluyor.
	for range 200 {
		conn, err := net.Dial("tcp4", addr)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close() }()
		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
		if _, err := conn.Write(startupMessage()); err != nil {
			t.Fatal(err)
		}
		kind, body, err := readMessage(conn)
		if err != nil {
			t.Fatal(err)
		}
		if kind != 'E' {
			continue
		}
		if code := errorCode(body); code != codeTooManyConnections {
			t.Fatalf("hata kodu %q", code)
		}
		if got, why := probe(t.Context(), addr); got != Accepting {
			t.Fatalf("sınır doluyken durum %d (%s)", got, why)
		}
		t.Log("sınır doldu: " + strings.ToValidUTF8(string(body), "?"))
		return
	}
	t.Fatal("bağlantı sınırı dolmadı, 53300 ölçülmedi")
}
