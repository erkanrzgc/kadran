package proxydrv

import "testing"

func oneRoute(ip string) RouteSet {
	return RouteSet{Routes: []ProxyRoute{{
		Domain:    "app.example.com",
		Upstreams: []ProxyUpstream{{IP: ip, Port: 8080}},
	}}}
}

// Ağ adresi, ağ geçidi (HOST'un kendisi) ve yayın adresi: hem eski /16
// ağlarında hem bootstrap'ın yazdığı /24 ağlarında (K-205). Ele geçmiş bir
// kadrand bunlardan birini upstream diye gönderirse Caddy trafiği hosta
// yönlendirirdi (B2/I6).
func TestFixedConfigRejectsDockerNetworkInfrastructureAddresses(t *testing.T) {
	for _, ip := range []string{
		"172.17.0.0", "172.17.0.1", "172.17.255.255",
		"172.18.0.0", "172.18.0.1", "172.18.255.255",
		"172.31.0.1", "172.31.255.255", "172.16.0.0", "172.16.0.1",
		"172.18.5.0", "172.18.5.1", "172.18.5.255", "172.31.255.1",
	} {
		if _, err := FixedConfig(oneRoute(ip)); err == nil {
			t.Errorf("%s accepted as an upstream", ip)
		}
	}
}

// Kontrol grubu: ağ geçidinin ve yayın adresinin yanındaki sıradan adresler
// kabul edilmeli; yoksa kural meşru konteynerleri de düşürürdü.
func TestFixedConfigAcceptsOrdinaryContainerAddresses(t *testing.T) {
	for _, ip := range []string{
		"172.18.0.2", "172.18.0.3", "172.18.0.254", "172.18.1.2",
		"172.18.5.254", "172.18.255.254", "172.31.255.254",
	} {
		if _, err := FixedConfig(oneRoute(ip)); err != nil {
			t.Errorf("%s rejected: %v", ip, err)
		}
	}
}
