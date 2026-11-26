package geo

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/Jungley8/subconverter-ng/internal/proxy"
)

func TestFlagAndLabel(t *testing.T) {
	if got := Flag("US"); got != "🇺🇸" {
		t.Errorf("Flag(US) = %q", got)
	}
	if got := Flag("JP"); got != "🇯🇵" {
		t.Errorf("Flag(JP) = %q", got)
	}
	if got := Label("HK"); got != "🇭🇰 香港" {
		t.Errorf("Label(HK) = %q", got)
	}
	if got := Label(CountryLAN); got != "🏠 内网" {
		t.Errorf("Label(LAN) = %q", got)
	}
	if got := Label(CountryUnknown); got != "🏳️ 未知" {
		t.Errorf("Label(?) = %q", got)
	}
	if got := Label("ZZ"); got != "🇿🇿 ZZ" {
		t.Errorf("Label(ZZ) = %q", got)
	}
	if got := normalizeCountry("uk"); got != "GB" {
		t.Errorf("normalizeCountry(uk) = %q", got)
	}
}

func TestAnnotate_PrivateSkipsNetwork(t *testing.T) {
	resetCache()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Error(w, "should not be called", http.StatusInternalServerError)
	}))
	defer srv.Close()

	nodes := []*proxy.Proxy{
		proxy.New("ss", "loop", "127.0.0.1", 1),
		proxy.New("ss", "lan", "10.1.2.3", 1),
		proxy.New("ss", "local", "localhost", 1),
		proxy.New("ss", "cgnat", "100.64.0.1", 1),
	}
	Annotate(context.Background(), nodes, Options{BaseURL: srv.URL, HTTPClient: srv.Client()})
	if hits.Load() != 0 {
		t.Fatalf("ipinfo hits = %d, want 0 for private addresses", hits.Load())
	}
	for _, n := range nodes {
		if n.Country != CountryLAN {
			t.Errorf("%s country = %q, want LAN", n.Name, n.Country)
		}
	}
}

func TestAnnotate_BatchAndCache(t *testing.T) {
	resetCache()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/batch" || r.Method != http.MethodPost {
			http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer secret" {
			http.Error(w, "token", http.StatusUnauthorized)
			return
		}
		if r.URL.RawQuery != "" {
			t.Errorf("token leaked into URL: %s", r.URL.String())
		}
		var ips []string
		if err := json.NewDecoder(r.Body).Decode(&ips); err != nil {
			t.Errorf("decode: %v", err)
		}
		out := map[string]any{}
		for _, ip := range ips {
			switch ip {
			case "1.2.3.4":
				out[ip] = map[string]string{"country": "us"}
			case "8.8.8.8":
				out[ip] = map[string]string{"country": "JP"}
			default:
				out[ip] = map[string]bool{"bogon": true}
			}
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	defer srv.Close()

	nodes := []*proxy.Proxy{
		proxy.New("ss", "a", "1.2.3.4", 1),
		proxy.New("ss", "b", "8.8.8.8", 1),
		proxy.New("ss", "c", "1.2.3.4", 443), // same IP, one query
	}
	opts := Options{BaseURL: srv.URL, Token: "secret", HTTPClient: srv.Client()}
	Annotate(context.Background(), nodes, opts)
	if hits.Load() != 1 {
		t.Fatalf("hits = %d, want 1 batch call", hits.Load())
	}
	if nodes[0].Country != "US" || nodes[2].Country != "US" {
		t.Errorf("1.2.3.4 country = %q / %q, want US", nodes[0].Country, nodes[2].Country)
	}
	if nodes[1].Country != "JP" {
		t.Errorf("8.8.8.8 country = %q, want JP", nodes[1].Country)
	}

	// The second conversion is served from the cache.
	again := []*proxy.Proxy{proxy.New("ss", "d", "8.8.8.8", 1)}
	Annotate(context.Background(), again, opts)
	if hits.Load() != 1 {
		t.Fatalf("hits = %d after cache, want 1", hits.Load())
	}
	if again[0].Country != "JP" {
		t.Errorf("cached country = %q", again[0].Country)
	}
}

func TestAnnotate_BatchFallsBackToSingle(t *testing.T) {
	resetCache()
	var single atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/batch" {
			http.NotFound(w, r)
			return
		}
		single.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]string{"country": "DE"})
	}))
	defer srv.Close()

	nodes := []*proxy.Proxy{
		proxy.New("ss", "a", "9.9.9.9", 1),
		proxy.New("ss", "b", "9.9.9.10", 1),
	}
	Annotate(context.Background(), nodes, Options{BaseURL: srv.URL, HTTPClient: srv.Client()})
	if single.Load() != 2 {
		t.Fatalf("single lookups = %d, want 2", single.Load())
	}
	if nodes[0].Country != "DE" || nodes[1].Country != "DE" {
		t.Errorf("countries = %q %q", nodes[0].Country, nodes[1].Country)
	}
}

func TestAnnotate_BatchTokenErrorFallsBackToSingle(t *testing.T) {
	resetCache()
	var single atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/batch" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"error":"API token required"}`))
			return
		}
		single.Add(1)
		country := "US"
		switch r.URL.Path {
		case "/8.8.8.8/json":
			country = "JP"
		case "/1.1.1.1/json":
			country = "KR"
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"country": country})
	}))
	defer srv.Close()

	nodes := []*proxy.Proxy{
		proxy.New("ss", "us", "1.2.3.4", 1),
		proxy.New("ss", "jp", "8.8.8.8", 1),
		proxy.New("ss", "kr", "1.1.1.1", 1),
	}
	Annotate(context.Background(), nodes, Options{BaseURL: srv.URL, HTTPClient: srv.Client()})
	if single.Load() != 3 {
		t.Fatalf("single lookups = %d, want 3", single.Load())
	}
	if nodes[0].Country != "US" || nodes[1].Country != "JP" || nodes[2].Country != "KR" {
		t.Errorf("countries = %q %q %q", nodes[0].Country, nodes[1].Country, nodes[2].Country)
	}
}

func TestAnnotate_AuthFailureDoesNotFanOut(t *testing.T) {
	resetCache()
	var single atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/batch" {
			single.Add(1)
		}
		http.Error(w, "no", http.StatusForbidden)
	}))
	defer srv.Close()

	nodes := []*proxy.Proxy{
		proxy.New("ss", "a", "203.0.113.9", 1), // documentation range is not queried... use a public IP
		proxy.New("ss", "b", "203.0.113.10", 1),
	}
	// 203.0.113.0/24 is TEST-NET-3 and is treated as non-public, so pick real-looking public IPs.
	nodes[0].Server = "1.0.0.1"
	nodes[1].Server = "1.0.0.2"
	Annotate(context.Background(), nodes, Options{BaseURL: srv.URL, Token: "bad", HTTPClient: srv.Client()})
	if single.Load() != 0 {
		t.Fatalf("single lookups = %d, want 0 after a rejected batch", single.Load())
	}
	if nodes[0].Country != CountryUnknown || nodes[1].Country != CountryUnknown {
		t.Errorf("countries = %q %q, want unknown", nodes[0].Country, nodes[1].Country)
	}
}

func TestAnnotate_HostnameResolvedLocally(t *testing.T) {
	resetCache()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/1.2.3.4/json" {
			http.Error(w, "path "+r.URL.Path, http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"country": "SG"})
	}))
	defer srv.Close()

	nodes := []*proxy.Proxy{proxy.New("ss", "edge", "Edge.Example.COM", 443)}
	Annotate(context.Background(), nodes, Options{
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
		LookupIP: func(context.Context, string) ([]net.IP, error) {
			return []net.IP{net.IPv4(1, 2, 3, 4)}, nil
		},
	})
	if nodes[0].Country != "SG" {
		t.Errorf("country = %q, want SG", nodes[0].Country)
	}
}

func TestAnnotate_DNSFailureIsUnknown(t *testing.T) {
	resetCache()
	nodes := []*proxy.Proxy{proxy.New("ss", "gone", "missing.example", 1)}
	Annotate(context.Background(), nodes, Options{
		LookupIP: func(context.Context, string) ([]net.IP, error) {
			return nil, context.DeadlineExceeded
		},
	})
	if nodes[0].Country != CountryUnknown {
		t.Errorf("country = %q, want unknown", nodes[0].Country)
	}
}
