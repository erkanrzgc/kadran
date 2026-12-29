package domaincheck

import (
	"slices"
	"testing"
)

func TestFreeNames(t *testing.T) {
	c := Checker{Resolver: fakeResolver{"ip4 my.server": {ips: []string{"192.0.2.10"}}, "ip6 v6.only": {ips: []string{"2001:db8::1"}}}}
	want := []string{"blog.192-0-2-10.sslip.io", "blog.192-0-2-10.nip.io"}
	for _, host := range []string{"192.0.2.10", "my.server"} {
		if got := c.FreeNames(t.Context(), "blog", host); !slices.Equal(got, want) {
			t.Errorf("%s → %v", host, got)
		}
	}
	// Sondaki tire DNS etiketinde geçersiz.
	if got := c.FreeNames(t.Context(), "blog-", "192.0.2.10"); !slices.Equal(got, want) {
		t.Errorf("tireli ad → %v", got)
	}
	for _, host := range []string{"", "10.0.0.5", "100.64.0.7", "127.0.0.1", "v6.only", "2001:db8::1", "bilinmeyen"} {
		if got := c.FreeNames(t.Context(), "blog", host); got != nil {
			t.Errorf("%q için adres verildi: %v", host, got)
		}
	}
}
