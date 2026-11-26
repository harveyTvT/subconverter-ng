package generator

import (
	"sort"
	"strconv"

	"github.com/Jungley8/subconverter-ng/internal/extconfig"
	"github.com/Jungley8/subconverter-ng/internal/geo"
	"github.com/Jungley8/subconverter-ng/internal/proxy"
)

// countrySelectGroup is the manual selector placed ahead of the per-country
// url-test groups. Rules with no other policy send traffic here.
const countrySelectGroup = "🌍 国家选择"

const countryTestURL = "http://www.gstatic.com/generate_204"

// prepareCountry prepends ipinfo country groups when opts.GroupByCountry is
// set and records how many countries were grouped. Nodes must already carry
// Proxy.Country (convert calls geo.Annotate). The returned config is a copy
// when groups were added, so the caller's config is left alone.
func prepareCountry(cfg *extconfig.Config, nodes []*proxy.Proxy, opts Options, res *Result) *extconfig.Config {
	next, n := withCountryGroups(cfg, nodes, opts)
	if res != nil {
		res.CountryGroups = n
	}
	return next
}

func withCountryGroups(cfg *extconfig.Config, nodes []*proxy.Proxy, opts Options) (*extconfig.Config, int) {
	if cfg == nil || !opts.GroupByCountry {
		return cfg, 0
	}
	extra, countries := countryGroupDefs(cfg, nodes)
	if countries == 0 {
		return cfg, 0
	}
	cloned := *cfg
	groups := make([]extconfig.ProxyGroup, 0, len(extra)+len(cfg.ProxyGroups))
	groups = append(groups, extra...)
	groups = append(groups, cfg.ProxyGroups...)
	cloned.ProxyGroups = groups
	// No rules of the user's own: point the default policy at the country
	// selector so the new groups are actually used.
	if len(cfg.Rulesets) == 0 && cfg.EnableRuleGenerator {
		cloned.Rulesets = []extconfig.Ruleset{{Group: extra[0].Name, Inline: "FINAL"}}
	}
	return &cloned, countries
}

// countryGroupDefs builds the selector plus one url-test group per country.
// Members are []literal selectors so a node name that contains regex
// metacharacters is still an exact member. countries is the number of
// per-country groups, not counting the selector.
func countryGroupDefs(cfg *extconfig.Config, nodes []*proxy.Proxy) ([]extconfig.ProxyGroup, int) {
	type bucket struct {
		code  string
		names []string
	}
	order := map[string]*bucket{}
	var codes []string
	for _, n := range nodes {
		if n == nil || n.Name == "" {
			continue
		}
		code := n.Country
		if code == "" {
			code = geo.CountryUnknown
		}
		b := order[code]
		if b == nil {
			b = &bucket{code: code}
			order[code] = b
			codes = append(codes, code)
		}
		b.names = append(b.names, n.Name)
	}
	if len(codes) == 0 {
		return nil, 0
	}
	sort.SliceStable(codes, func(i, j int) bool {
		a, b := order[codes[i]], order[codes[j]]
		if len(a.names) != len(b.names) {
			return len(a.names) > len(b.names)
		}
		return a.code < b.code
	})

	used := map[string]bool{}
	for _, g := range cfg.ProxyGroups {
		used[g.Name] = true
	}
	for _, n := range nodes {
		if n != nil && n.Name != "" {
			used[n.Name] = true
		}
	}

	selectName := uniqueGroupName(countrySelectGroup, used)
	selectSelectors := make([]string, 0, len(codes)+1)
	groups := make([]extconfig.ProxyGroup, 0, len(codes)+1)
	perCountry := make([]extconfig.ProxyGroup, 0, len(codes))
	for _, code := range codes {
		b := order[code]
		name := uniqueGroupName(geo.Label(code), used)
		selectors := make([]string, len(b.names))
		for i, nodeName := range b.names {
			selectors[i] = "[]" + nodeName
		}
		perCountry = append(perCountry, extconfig.ProxyGroup{
			Name:      name,
			Type:      "url-test",
			Selectors: selectors,
			TestURL:   countryTestURL,
			Interval:  300,
			Tolerance: 50,
		})
		selectSelectors = append(selectSelectors, "[]"+name)
	}
	selectSelectors = append(selectSelectors, "[]DIRECT")
	groups = append(groups, extconfig.ProxyGroup{
		Name:      selectName,
		Type:      "select",
		Selectors: selectSelectors,
	})
	groups = append(groups, perCountry...)
	return groups, len(perCountry)
}

func uniqueGroupName(base string, used map[string]bool) string {
	if base == "" {
		base = "国家"
	}
	if !used[base] {
		used[base] = true
		return base
	}
	for i := 2; ; i++ {
		candidate := base + " " + strconv.Itoa(i)
		if !used[candidate] {
			used[candidate] = true
			return candidate
		}
	}
}

// keepEmitted returns nodes whose names were actually written for this target.
func keepEmitted(nodes []*proxy.Proxy, emitted map[string]bool) []*proxy.Proxy {
	out := make([]*proxy.Proxy, 0, len(emitted))
	for _, n := range nodes {
		if n != nil && emitted[n.Name] {
			out = append(out, n)
		}
	}
	return out
}
