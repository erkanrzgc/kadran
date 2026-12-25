package dbsetup

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

// State, gözetmenin gördüğü veritabanı durumudur. Sıfır değeri geçersizdir.
type State int

const (
	_ State = iota
	// Missing: konteyner yok.
	Missing
	// Stopped: konteyner var ama çalışmıyor.
	Stopped
	// Silent: konteyner çalışıyor, sunucu beklenen yanıtı vermiyor.
	Silent
	// Starting: sunucu yanıt veriyor ama henüz bağlantı kabul etmiyor
	// (açılış, çökme sonrası toparlanma, kapanış).
	Starting
	// Accepting: sunucu parola soruyor ya da bağlantı sınırı dolu.
	Accepting
)

// Postgres'in yaşadığını gösteren hata kodları (SQLSTATE).
const (
	codeCannotConnectNow   = "57P03"
	codeTooManyConnections = "53300"
)

const (
	probeTimeout = 1500 * time.Millisecond
	// probeMaxBody, yanıt gövdesinin sınırıdır: uzunluğu konteyner söylüyor.
	probeMaxBody = 4 << 10
	// protocolVersion, ön uç/arka uç protokolü 3.0.
	protocolVersion = 3 << 16
)

// probe, Postgres'e bağlantı isteği yollar ve ilk yanıtına bakar. Parola
// göndermez, oturum açmaz. İkinci değer Accepting dışında sebeptir.
func probe(ctx context.Context, addr string) (State, string) {
	// İletinin tamamı okunuyor: okunmamış baytla kapatmak bağlantıyı RST ile
	// keser.
	return exchange(ctx, addr, startupMessage(), func(r io.Reader) (State, string) {
		kind, body, err := readMessage(r)
		if err != nil {
			return Silent, err.Error()
		}
		return classify(kind, body)
	})
}

// exchange, sunucuya tek bir ileti yollar ve yanıtı read'e okutur; hepsi
// probeTimeout içinde.
func exchange(
	ctx context.Context, addr string, message []byte, read func(io.Reader) (State, string),
) (State, string) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp4", addr)
	if err != nil {
		return Silent, err.Error()
	}
	defer func() { _ = conn.Close() }()
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			return Silent, err.Error()
		}
	}
	if _, err := conn.Write(message); err != nil {
		return Silent, err.Error()
	}
	return read(conn)
}

func startupMessage() []byte {
	params := "user\x00app\x00database\x00app\x00\x00"
	msg := binary.BigEndian.AppendUint32(nil, uint32(8+len(params))) //nolint:gosec // sabit, kısa
	msg = binary.BigEndian.AppendUint32(msg, protocolVersion)
	return append(msg, params...)
}

// readMessage, bir sunucu iletisini okur: tür (1 bayt), kendisi dahil uzunluk
// (4 bayt), gövde.
func readMessage(r io.Reader) (kind byte, body []byte, err error) {
	var head [5]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, nil, fmt.Errorf("no answer: %w", err)
	}
	size := binary.BigEndian.Uint32(head[1:])
	if size < 4 || size > probeMaxBody {
		return 0, nil, errors.New("the answer is not from Postgres")
	}
	body = make([]byte, size-4)
	if _, err := io.ReadFull(r, body); err != nil {
		return 0, nil, fmt.Errorf("incomplete answer: %w", err)
	}
	return head[0], body, nil
}

func classify(kind byte, body []byte) (State, string) {
	switch kind {
	case 'R':
		// Sıfır "parola gerekmiyor" demek; bizim kurulumumuz hep sorar.
		if len(body) < 4 || binary.BigEndian.Uint32(body) == 0 {
			return Silent, "the server did not ask for a password"
		}
		return Accepting, ""
	case 'E':
		switch code := errorCode(body); code {
		case codeCannotConnectNow:
			return Starting, "the database is starting up or shutting down"
		case codeTooManyConnections:
			return Accepting, ""
		default:
			return Silent, fmt.Sprintf("the server answered with error %q", code)
		}
	default:
		return Silent, "the answer is not from Postgres"
	}
}

// errorCode, hata iletisindeki SQLSTATE'i bulur. Gövde, tür baytıyla başlayan
// ve sıfırla biten alanlardan oluşur.
func errorCode(body []byte) string {
	for field := range bytes.SplitSeq(body, []byte{0}) {
		if len(field) > 0 && field[0] == 'C' {
			return string(field[1:])
		}
	}
	return ""
}
