package execclient

import (
	"errors"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestNetworkGoneIsReadFromDockersAnswer(t *testing.T) {
	id := strings.Repeat("5e", 32)
	for text, want := range map[string]bool{
		// Docker 29.1.3'te ölçüldü: önce çalışmış konteyner, silinen ağ.
		"docker: HTTP 404: failed to set up container networking: network " + id + " not found": true,
		"docker: HTTP 404: No such container: " + id:                                            false,
		// Adla aranan ağ konteynerin bağlandığı ağ değildir.
		"docker: HTTP 404: network kadran-blog not found": false,
	} {
		if got := NetworkGone(status.Error(codes.Unknown, text)); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
	if NetworkGone(nil) || NetworkGone(errors.New("bağlantı koptu")) {
		t.Error("başka hata ağ silinmiş sayıldı")
	}
}
