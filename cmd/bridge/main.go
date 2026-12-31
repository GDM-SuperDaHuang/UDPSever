// Command bridge serves the browser client and relays /play to a separate UDP server.
package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func port(key, fallback string) string {
	n, err := strconv.ParseUint(env(key, fallback), 10, 16)
	if err != nil || n == 0 {
		log.Fatalf("invalid %s", key)
	}
	return strconv.Itoa(int(n))
}

func lanPrefix() (netip.Prefix, error) {
	ip := os.Getenv("MEADOW_LAN")
	if ip == "" {
		return netip.Prefix{}, nil
	}
	addr, err := netip.ParseAddr(ip)
	if err != nil || !addr.Is4() || !addr.IsPrivate() {
		return netip.Prefix{}, fmt.Errorf("expected a private IPv4 address, got %q", ip)
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return netip.Prefix{}, err
	}
	for _, nic := range addrs {
		p, err := netip.ParsePrefix(nic.String())
		if err == nil && p.Addr() == addr {
			return p, nil
		}
	}
	return netip.Prefix{}, fmt.Errorf("MEADOW_LAN %s is not assigned to this host", ip)
}

func restrict(next http.Handler, prefix netip.Prefix, host string) http.Handler {
	ip, port, _ := net.SplitHostPort(host)
	localHost := net.JoinHostPort("localhost", port)
	if port == "80" {
		host, localHost = ip, "localhost"
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peer, err := netip.ParseAddrPort(r.RemoteAddr)
		local := ip == "127.0.0.1" && r.Host == localHost
		if err != nil || !prefix.Contains(peer.Addr()) || (r.Host != host && !local) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Docker may translate both the peer address and the published port.
// Accept local IP literals and localhost without trusting arbitrary DNS names.
func dockerHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		ip, _ := netip.ParseAddr(host)
		if host != "localhost" && !(ip.Is4() && (ip.IsLoopback() || ip.IsPrivate())) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func listeners(mux http.Handler, webPort string, docker bool) (map[string]http.Handler, error) {
	servers := make(map[string]http.Handler)
	if docker {
		servers[net.JoinHostPort("0.0.0.0", webPort)] = dockerHandler(mux)
		return servers, nil
	}
	lan, err := lanPrefix()
	if err != nil {
		return nil, err
	}
	for _, network := range []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), lan} {
		if network.IsValid() {
			addr := net.JoinHostPort(network.Addr().String(), webPort)
			servers[addr] = restrict(mux, network, addr)
		}
	}
	return servers, nil
}

func main() {
	root := flag.String("root", "native/release/web", "directory containing the browser build")
	docker := flag.Bool("docker", false, "listen on all container interfaces for Docker port forwarding")
	flag.Parse()
	if _, err := os.Stat(filepath.Join(*root, "index.html")); err != nil {
		log.Fatal(err)
	}
	target, err := net.ResolveUDPAddr("udp4", net.JoinHostPort(env("UDP_HOST", "127.0.0.1"), port("UDP_PORT", "9000")))
	if err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /play", relay(target))
	mux.Handle("GET /", pages(os.DirFS(*root)))
	servers, err := listeners(mux, port("PORT", "8181"), *docker)
	if err != nil {
		log.Fatal(err)
	}
	done := make(chan error, len(servers))
	for addr, handler := range servers {
		listener, err := net.Listen("tcp4", addr)
		if err != nil {
			log.Fatal(err)
		}
		server := &http.Server{
			Handler:           handler,
			ReadHeaderTimeout: 5 * time.Second,
			IdleTimeout:       60 * time.Second,
		}
		log.Printf("http://%s/ -> udp://%s", addr, target)
		go func() { done <- server.Serve(listener) }()
	}
	log.Fatal(<-done)
}
