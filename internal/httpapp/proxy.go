package httpapp

import (
	"net"
	"net/http"
	"net/netip"
)

func WithTrustedProxies(next http.Handler, proxyNetworks []netip.Prefix) http.Handler {
	if len(proxyNetworks) == 0 {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peer, peerErr := netip.ParseAddr(directClient(r))
		headers := r.Header.Values("X-Real-IP")
		if peerErr == nil && len(headers) == 1 {
			client, err := netip.ParseAddr(headers[0])
			if err == nil && client.Zone() == "" {
				for _, network := range proxyNetworks {
					if network.Contains(peer.Unmap()) {
						r = r.Clone(r.Context())
						r.RemoteAddr = net.JoinHostPort(client.Unmap().String(), "0")
						break
					}
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}
