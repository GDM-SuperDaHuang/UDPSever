package main

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"testing/fstest"
)

func TestPages(t *testing.T) {
	root := fstest.MapFS{
		"index.html":       {Data: []byte("home")},
		"CloudMeadow.wasm": {Data: []byte("wasm")},
		"CloudMeadow.js":   {Data: []byte("loader")},
		"CloudMeadow.data": {Data: []byte("data")},
		"private.json":     {Data: []byte("private")},
	}
	for _, tc := range []struct {
		url  string
		code int
		mime string
	}{
		{"/", 200, "text/html"},
		{"/CloudMeadow.wasm", 200, "application/wasm"},
		{"/CloudMeadow.js", 200, "text/javascript"},
		{"/CloudMeadow.data", 200, "application/octet-stream"},
		{"/private.json", 404, ""},
		{"/skills.js", 404, ""},
	} {
		w := httptest.NewRecorder()
		pages(root).ServeHTTP(w, httptest.NewRequest("GET", tc.url, nil))
		if w.Code != tc.code || !strings.HasPrefix(w.Header().Get("Content-Type"), tc.mime) {
			t.Errorf("%s: %d %s", tc.url, w.Code, w.Header().Get("Content-Type"))
		}
	}
}

func TestLAN(t *testing.T) {
	t.Setenv("MEADOW_LAN", "")
	if p, err := lanPrefix(); err != nil || p.IsValid() {
		t.Fatal("unexpected LAN listener")
	}
	t.Setenv("MEADOW_LAN", "0.0.0.0")
	if _, err := lanPrefix(); err == nil {
		t.Fatal("accepted wildcard listener")
	}

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	handler := restrict(next, netip.MustParsePrefix("192.168.2.81/23"), "192.168.2.81:8090")
	for _, tc := range []struct {
		peer, host string
		code       int
	}{
		{"192.168.3.8:5000", "192.168.2.81:8090", 204},
		{"192.168.4.8:5000", "192.168.2.81:8090", 403},
		{"192.168.2.8:5000", "unrelated.invalid:8090", 403},
	} {
		req := httptest.NewRequest("GET", "http://"+tc.host+"/", nil)
		req.RemoteAddr = tc.peer
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != tc.code {
			t.Errorf("peer %s host %s: %d", tc.peer, tc.host, w.Code)
		}
	}
}

func TestDockerListeners(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	t.Setenv("MEADOW_LAN", "")
	if servers, err := listeners(next, "8090", false); err != nil || len(servers) != 1 || servers["127.0.0.1:8090"] == nil {
		t.Fatal("expected only loopback listener")
	}
	servers, err := listeners(next, "8080", true)
	if err != nil || len(servers) != 1 || servers["0.0.0.0:8080"] == nil {
		t.Fatalf("Docker listener: %v, %v", servers, err)
	}
	for _, tc := range []struct {
		host string
		code int
	}{
		{"127.0.0.1:18080", 204},
		{"localhost:18080", 204},
		{"192.168.2.81:8080", 204},
		{"192.168.2.81", 204},
		{"unrelated.invalid:8080", 403},
		{"0.0.0.0:8080", 403},
		{"203.0.113.1:8080", 403},
	} {
		req := httptest.NewRequest("GET", "http://"+tc.host+"/", nil)
		req.RemoteAddr = "172.18.0.1:5000"
		w := httptest.NewRecorder()
		servers["0.0.0.0:8080"].ServeHTTP(w, req)
		if w.Code != tc.code {
			t.Errorf("host %s: %d", tc.host, w.Code)
		}
	}
}
