package convert

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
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
	if diag.CountryGroups != 0 {
		t.Errorf("CountryGroups = %d, want 0", diag.CountryGroups)
	}
	text := string(out)
	if strings.Contains(text, "国家选择") {
		t.Fatalf("country lookup changed groups or the default rule:\n%s", text)
	}
	var doc struct {
		Proxies []struct {
			Name string `yaml:"name"`
		} `yaml:"proxies"`
	}
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("yaml: %v\n%s", err, out)
	}
	names := map[string]bool{}
	for _, p := range doc.Proxies {
		names[p.Name] = true
	}
	if !names["美国 alpha"] || !names["日本 beta"] {
		t.Errorf("proxies = %+v, want country words on the node names", doc.Proxies)
	}
}
