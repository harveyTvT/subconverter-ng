package convert

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/Jungley8/subconverter-ng/internal/generator"
	"github.com/Jungley8/subconverter-ng/internal/geo"
)

func TestRun_CountryGroupsFromIPInfo(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/batch" {
			http.NotFound(w, r)
			return
		}
		var ips []string
		if err := json.NewDecoder(r.Body).Decode(&ips); err != nil {
			t.Errorf("decode batch: %v", err)
			return
		}
		out := map[string]any{}
		for _, ip := range ips {
			switch ip {
			case "1.2.3.4":
				out[ip] = map[string]string{"country": "US"}
			case "8.8.8.8":
				out[ip] = map[string]string{"country": "JP"}
			default:
				out[ip] = map[string]string{"country": "DE"}
			}
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	defer srv.Close()

	off := false
	req := Request{
		Target: "clash",
		SubURLs: []string{
			"ss://" + b64("aes-256-gcm:pass") + "@1.2.3.4:8388#alpha",
			"ss://" + b64("aes-256-gcm:pass") + "@8.8.8.8:8388#beta",
		},
		Gen: generator.Options{GroupByCountry: true},
		Geo: geo.Options{BaseURL: srv.URL, HTTPClient: srv.Client()},
		// Keep the node names stable so the group members are predictable.
		AddEmoji:    &off,
		RemoveEmoji: &off,
	}
	out, diag, err := Run(context.Background(), fakeFetcher{}, req)
	if err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 1 {
		t.Fatalf("ipinfo requests = %d, want 1 batch", hits.Load())
	}
	if diag.CountryGroups != 2 {
		t.Errorf("CountryGroups = %d, want 2", diag.CountryGroups)
	}
	var doc struct {
		ProxyGroups []struct {
			Name    string   `yaml:"name"`
			Proxies []string `yaml:"proxies"`
		} `yaml:"proxy-groups"`
		Rules []string `yaml:"rules"`
	}
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("yaml: %v\n%s", err, out)
	}
	if len(doc.ProxyGroups) < 3 || doc.ProxyGroups[0].Name != "🌍 国家选择" {
		t.Fatalf("groups = %+v", doc.ProxyGroups)
	}
	found := map[string][]string{}
	for _, g := range doc.ProxyGroups {
		found[g.Name] = g.Proxies
	}
	if got := found["🇺🇸 美国"]; len(got) != 1 || got[0] != "美国 alpha" {
		t.Errorf("US group = %v", got)
	}
	if got := found["🇯🇵 日本"]; len(got) != 1 || got[0] != "日本 beta" {
		t.Errorf("JP group = %v", got)
	}
	if len(doc.Rules) != 1 || doc.Rules[0] != "MATCH,🌍 国家选择" {
		t.Errorf("rules = %v", doc.Rules)
	}
}
