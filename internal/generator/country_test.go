package generator

import (
	"context"
	"strings"
	"testing"

	"github.com/Jungley8/subconverter-ng/internal/extconfig"
	"github.com/Jungley8/subconverter-ng/internal/geo"
	"github.com/Jungley8/subconverter-ng/internal/proxy"
	"gopkg.in/yaml.v3"
)

func countryNodes() []*proxy.Proxy {
	nodes := []*proxy.Proxy{
		proxy.New("ss", "a+b", "1.1.1.1", 1),
		proxy.New("ss", "plain", "1.1.1.2", 1),
		proxy.New("ss", "tokyo", "1.0.0.1", 1),
		proxy.New("ss", "home", "10.0.0.1", 1),
	}
	nodes[0].Country = "US"
	nodes[1].Country = "US"
	nodes[2].Country = "JP"
	nodes[3].Country = geo.CountryLAN
	return nodes
}

func TestGenerateClash_CountryGroups(t *testing.T) {
	cfg := &extconfig.Config{
		EnableRuleGenerator: true,
		ProxyGroups: []extconfig.ProxyGroup{{
			Name: "Custom", Type: "select", Selectors: []string{".*"},
		}},
	}
	res, err := GenerateClash(context.Background(), countryNodes(), cfg, fakeFetcher{}, Options{GroupByCountry: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.CountryGroups != 3 {
		t.Errorf("CountryGroups = %d, want 3 (US, JP, LAN)", res.CountryGroups)
	}
	var doc struct {
		ProxyGroups []struct {
			Name    string   `yaml:"name"`
			Type    string   `yaml:"type"`
			Proxies []string `yaml:"proxies"`
		} `yaml:"proxy-groups"`
		Rules []string `yaml:"rules"`
	}
	if err := yaml.Unmarshal(res.Output, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.ProxyGroups) < 4 {
		t.Fatalf("groups = %d, want selector + 3 countries + Custom", len(doc.ProxyGroups))
	}
	if doc.ProxyGroups[0].Name != "🌍 国家选择" || doc.ProxyGroups[0].Type != "select" {
		t.Fatalf("first group = %+v", doc.ProxyGroups[0])
	}
	// US has two nodes, so it sorts ahead of JP and 内网.
	if doc.ProxyGroups[1].Name != "🇺🇸 美国" {
		t.Errorf("group[1] = %q, want 🇺🇸 美国", doc.ProxyGroups[1].Name)
	}
	got := doc.ProxyGroups[1].Proxies
	if len(got) != 2 || got[0] != "a+b" || got[1] != "plain" {
		t.Errorf("US members = %v, want [a+b plain] (literal, not a regex)", got)
	}
	names := map[string]bool{}
	for _, g := range doc.ProxyGroups {
		names[g.Name] = true
	}
	for _, want := range []string{"🇯🇵 日本", "🏠 内网", "Custom"} {
		if !names[want] {
			t.Errorf("missing group %q", want)
		}
	}
	if len(doc.Rules) != 1 || doc.Rules[0] != "MATCH,🌍 国家选择" {
		t.Errorf("rules = %v, want MATCH to the country selector", doc.Rules)
	}
	// The caller's group list is not rewritten.
	if len(cfg.ProxyGroups) != 1 || cfg.ProxyGroups[0].Name != "Custom" {
		t.Errorf("caller config was mutated: %+v", cfg.ProxyGroups)
	}
}

func TestGenerateClash_CountryGroupsKeepExistingRules(t *testing.T) {
	cfg := &extconfig.Config{
		EnableRuleGenerator: true,
		ProxyGroups: []extconfig.ProxyGroup{{
			Name: "Custom", Type: "select", Selectors: []string{".*"},
		}},
		Rulesets: []extconfig.Ruleset{{Group: "Custom", Inline: "FINAL"}},
	}
	res, err := GenerateClash(context.Background(), countryNodes(), cfg, fakeFetcher{}, Options{GroupByCountry: true})
	if err != nil {
		t.Fatal(err)
	}
	out := string(res.Output)
	if !strings.Contains(out, "MATCH,Custom") {
		t.Errorf("existing FINAL rule missing:\n%s", out)
	}
	if strings.Contains(out, "MATCH,🌍 国家选择") {
		t.Error("country selector must not replace an existing rule list")
	}
}

func TestGenerateClash_CountryOffLeavesGroups(t *testing.T) {
	nodes := countryNodes()
	cfg := &extconfig.Config{EnableRuleGenerator: true}
	res, err := GenerateClash(context.Background(), nodes, cfg, fakeFetcher{}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if res.CountryGroups != 0 || strings.Contains(string(res.Output), "国家选择") {
		t.Fatalf("country grouping ran with the flag off:\n%s", res.Output)
	}
}

func TestGenerateSurge_CountryGroupRefs(t *testing.T) {
	cfg := &extconfig.Config{EnableRuleGenerator: true}
	res, err := GenerateSurge(context.Background(), countryNodes(), cfg, fakeFetcher{}, Options{GroupByCountry: true})
	if err != nil {
		t.Fatal(err)
	}
	out := string(res.Output)
	if !strings.Contains(out, "🌍 国家选择 = select, 🇺🇸 美国,") {
		t.Errorf("surge selector dropped the country group ref:\n%s", out)
	}
	if !strings.Contains(out, "🇺🇸 美国 = url-test, a+b, plain") {
		t.Errorf("surge country group missing nodes:\n%s", out)
	}
}
