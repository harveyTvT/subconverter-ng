package geo

import (
	"regexp"
	"strings"
)

// Keywords and patterns are the region groups shipped by ACL4SSR
// (ACL4SSR_Online.ini and ACL4SSR_Online_Full_MultiMode.ini). Those groups
// match the node name, not the IP. A lowercase "us" inside a hostname does
// not match "US", so the name has to carry one of these words.
var acl4ssrKeyword = map[string]string{
	"HK": "香港",
	"JP": "日本",
	"US": "美国",
	"TW": "台湾",
	"SG": "新加坡",
	"KR": "韩国",
}

var acl4ssrPattern = map[string]*regexp.Regexp{
	"HK": regexp.MustCompile(`港|HK|hk|Hong Kong|HongKong|hongkong`),
	"JP": regexp.MustCompile(`日本|川日|东京|大阪|泉日|埼玉|沪日|深日|JP|Japan`),
	"US": regexp.MustCompile(`美|波特兰|达拉斯|俄勒冈|凤凰城|费利蒙|硅谷|拉斯维加斯|洛杉矶|圣何塞|圣克拉拉|西雅图|芝加哥|US|United States`),
	"TW": regexp.MustCompile(`台|新北|彰化|TW|Taiwan`),
	"SG": regexp.MustCompile(`新加坡|坡|狮城|SG|Singapore`),
	"KR": regexp.MustCompile(`KR|Korea|KOR|首尔|韩|韓`),
}

// NodeKeyword is the country word written into a node name so ACL4SSR's
// region regex accepts it. HK/JP/US/TW/SG/KR use that config's own words.
// Any other country uses its Chinese name, unless that name would also match
// a different region (亚美尼亚 contains 美), in which case the ISO code is
// used. LAN and unknown return empty: they must not enter a region group.
func NodeKeyword(code string) string {
	switch code {
	case "", CountryUnknown, CountryLAN:
		return ""
	}
	if kw, ok := acl4ssrKeyword[code]; ok {
		return kw
	}
	name := names[code]
	if name == "" {
		name = code
	}
	if matchesForeignRegion(code, name) {
		return code
	}
	return name
}

// StampName prefixes name with NodeKeyword when the name does not already
// satisfy that country's ACL4SSR pattern. The original name is kept after
// the keyword.
func StampName(code, name string) string {
	kw := NodeKeyword(code)
	if kw == "" || name == "" {
		return name
	}
	if re := acl4ssrPattern[code]; re != nil && re.MatchString(name) {
		return name
	}
	if strings.Contains(name, kw) {
		return name
	}
	return kw + " " + name
}

func matchesForeignRegion(code, s string) bool {
	for region, re := range acl4ssrPattern {
		if region == code {
			continue
		}
		if re.MatchString(s) {
			return true
		}
	}
	return false
}
