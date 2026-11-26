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

func TestGenerateClash_CountryStampDoesNotAddGroups(t *testing.T) {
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
	if res.CountryGroups != 0 {
		t.Errorf("CountryGroups = %d, want 0", res.CountryGroups)
	}
	out := string(res.Output)
	if strings.Contains(out, "国家选择") || strings.Contains(out, "🇺🇸 美国") {
		t.Fatalf("country lookup added a proxy group:\n%s", out)
	}
	if !strings.Contains(out, "美国 a+b") || !strings.Contains(out, "日本 tokyo") {
		t.Fatalf("node names were not stamped:\n%s", out)
	}
	if strings.Contains(out, "美国 home") {
		t.Fatalf("LAN node was stamped:\n%s", out)
	}
	if !strings.Contains(out, "MATCH,Custom") || strings.Contains(out, "MATCH,🌍") {
		t.Fatalf("default rule changed:\n%s", out)
	}
	if len(cfg.ProxyGroups) != 1 || cfg.ProxyGroups[0].Name != "Custom" {
		t.Errorf("caller config was mutated: %+v", cfg.ProxyGroups)
	}
}

func TestGenerateClash_CountryOffLeavesNames(t *testing.T) {
	nodes := countryNodes()
	cfg := &extconfig.Config{EnableRuleGenerator: true}
	res, err := GenerateClash(context.Background(), nodes, cfg, fakeFetcher{}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	out := string(res.Output)
	if strings.Contains(out, "国家选择") || strings.Contains(out, "美国 a+b") {
		t.Fatalf("country naming ran with the flag off:\n%s", out)
	}
}

func TestGenerateClash_CountryNameMatchesACL4SSR(t *testing.T) {
	nodes := []*proxy.Proxy{
		proxy.New("ss", "bwg-us-01.harvey.pub", "1.1.1.1", 1),
		proxy.New("ss", "dm-jp-02.harvey.pub", "1.0.0.1", 1),
		proxy.New("ss", "ncck-kr-01.harvey.pub", "1.0.0.2", 1),
		proxy.New("ss", "c37s5.portablesubmarines.com", "1.0.0.3", 1),
	}
	nodes[0].Country = "US"
	nodes[1].Country = "JP"
	nodes[2].Country = "KR"
	nodes[3].Country = "NL"
	cfg := &extconfig.Config{
		EnableRuleGenerator: true,
		ProxyGroups: []extconfig.ProxyGroup{
			{Name: "🇺🇲 美国节点", Type: "url-test", Selectors: []string{`美|波特兰|达拉斯|俄勒冈|凤凰城|费利蒙|硅谷|拉斯维加斯|洛杉矶|圣何塞|圣克拉拉|西雅图|芝加哥|US|United States`}},
			{Name: "🇯🇵 日本节点", Type: "url-test", Selectors: []string{`日本|川日|东京|大阪|泉日|埼玉|沪日|深日|JP|Japan`}},
			{Name: "🇰🇷 韩国节点", Type: "url-test", Selectors: []string{`KR|Korea|KOR|首尔|韩|韓`}},
		},
	}
	res, err := GenerateClash(context.Background(), nodes, cfg, fakeFetcher{}, Options{GroupByCountry: true})
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		ProxyGroups []struct {
			Name    string   `yaml:"name"`
			Proxies []string `yaml:"proxies"`
		} `yaml:"proxy-groups"`
	}
	if err := yaml.Unmarshal(res.Output, &doc); err != nil {
		t.Fatal(err)
	}
	found := map[string][]string{}
	for _, g := range doc.ProxyGroups {
		found[g.Name] = g.Proxies
	}
	if got := found["🇺🇲 美国节点"]; len(got) != 1 || got[0] != "美国 bwg-us-01.harvey.pub" {
		t.Errorf("美国节点 = %v", got)
	}
	if got := found["🇯🇵 日本节点"]; len(got) != 1 || got[0] != "日本 dm-jp-02.harvey.pub" {
		t.Errorf("日本节点 = %v", got)
	}
	if got := found["🇰🇷 韩国节点"]; len(got) != 1 || got[0] != "韩国 ncck-kr-01.harvey.pub" {
		t.Errorf("韩国节点 = %v", got)
	}
	for _, g := range []string{"🇺🇲 美国节点", "🇯🇵 日本节点", "🇰🇷 韩国节点"} {
		for _, m := range found[g] {
			if strings.Contains(m, "c37s5") {
				t.Errorf("%s stole the NL node %q", g, m)
			}
		}
	}
	if strings.Contains(string(res.Output), "国家选择") {
		t.Fatal("country lookup added a 国家选择 group or rule")
	}
}
