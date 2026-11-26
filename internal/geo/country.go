// Package geo resolves a proxy server address to a country.
//
// The lookup talks to ipinfo.io. Only a public IP is sent: hostnames are
// resolved locally, and private or loopback addresses never leave the process.
package geo

import "strings"

// Country codes stored on a proxy when ipinfo.io does not return an ISO code.
const (
	// CountryLAN is a private, loopback, or link-local server address.
	CountryLAN = "LAN"
	// CountryUnknown is a public address whose country could not be resolved.
	CountryUnknown = "?"
)

// names is the Chinese label for ISO 3166-1 alpha-2 codes that show up often
// on proxy subscriptions. A code missing from this map is still grouped; the
// group title falls back to the code itself.
var names = map[string]string{
	"AD": "安道尔", "AE": "阿联酋", "AF": "阿富汗", "AL": "阿尔巴尼亚", "AM": "亚美尼亚",
	"AR": "阿根廷", "AT": "奥地利", "AU": "澳大利亚", "AZ": "阿塞拜疆", "BA": "波黑",
	"BD": "孟加拉国", "BE": "比利时", "BG": "保加利亚", "BH": "巴林", "BN": "文莱",
	"BO": "玻利维亚", "BR": "巴西", "BY": "白俄罗斯", "CA": "加拿大", "CH": "瑞士",
	"CL": "智利", "CN": "中国", "CO": "哥伦比亚", "CR": "哥斯达黎加", "CY": "塞浦路斯",
	"CZ": "捷克", "DE": "德国", "DK": "丹麦", "DO": "多米尼加", "EC": "厄瓜多尔",
	"EE": "爱沙尼亚", "EG": "埃及", "ES": "西班牙", "FI": "芬兰", "FR": "法国",
	"GB": "英国", "GE": "格鲁吉亚", "GI": "直布罗陀", "GR": "希腊", "GU": "关岛",
	"HK": "香港", "HR": "克罗地亚", "HU": "匈牙利", "ID": "印度尼西亚", "IE": "爱尔兰",
	"IL": "以色列", "IN": "印度", "IQ": "伊拉克", "IR": "伊朗", "IS": "冰岛",
	"IT": "意大利", "JE": "泽西", "JM": "牙买加", "JO": "约旦", "JP": "日本",
	"KE": "肯尼亚", "KG": "吉尔吉斯斯坦", "KH": "柬埔寨", "KR": "韩国", "KW": "科威特",
	"KZ": "哈萨克斯坦", "LA": "老挝", "LK": "斯里兰卡", "LT": "立陶宛", "LU": "卢森堡",
	"LV": "拉脱维亚", "MA": "摩洛哥", "MD": "摩尔多瓦", "ME": "黑山", "MK": "北马其顿",
	"MM": "缅甸", "MN": "蒙古", "MO": "澳门", "MT": "马耳他", "MU": "毛里求斯",
	"MV": "马尔代夫", "MX": "墨西哥", "MY": "马来西亚", "NG": "尼日利亚", "NL": "荷兰",
	"NO": "挪威", "NP": "尼泊尔", "NZ": "新西兰", "OM": "阿曼", "PA": "巴拿马",
	"PE": "秘鲁", "PH": "菲律宾", "PK": "巴基斯坦", "PL": "波兰", "PR": "波多黎各",
	"PT": "葡萄牙", "QA": "卡塔尔", "RE": "留尼汪", "RO": "罗马尼亚", "RS": "塞尔维亚",
	"RU": "俄罗斯", "SA": "沙特阿拉伯", "SC": "塞舌尔", "SE": "瑞典", "SG": "新加坡",
	"SI": "斯洛文尼亚", "SK": "斯洛伐克", "TH": "泰国", "TJ": "塔吉克斯坦", "TM": "土库曼斯坦",
	"TR": "土耳其", "TW": "台湾", "UA": "乌克兰", "US": "美国", "UY": "乌拉圭",
	"UZ": "乌兹别克斯坦", "VE": "委内瑞拉", "VN": "越南", "ZA": "南非",
}

// Flag returns the regional-indicator emoji for a two-letter country code.
func Flag(code string) string {
	if len(code) != 2 {
		return "🏳️"
	}
	a, b := rune(code[0]), rune(code[1])
	if a < 'A' || a > 'Z' || b < 'A' || b > 'Z' {
		return "🏳️"
	}
	return string([]rune{0x1F1E6 + (a - 'A'), 0x1F1E6 + (b - 'A')})
}

// Label is the proxy-group title for a country code: flag plus Chinese name.
// LAN and unknown have fixed titles. An ISO code without a Chinese name uses
// the code itself, so the group is still distinct.
func Label(code string) string {
	switch code {
	case "", CountryUnknown:
		return "🏳️ 未知"
	case CountryLAN:
		return "🏠 内网"
	}
	name := names[code]
	if name == "" {
		name = code
	}
	return Flag(code) + " " + name
}

// normalizeCountry returns an uppercase ISO alpha-2 code, or empty when s is
// not one. "UK" is accepted as an alias of GB.
func normalizeCountry(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	if s == "UK" {
		s = "GB"
	}
	if len(s) != 2 || s[0] < 'A' || s[0] > 'Z' || s[1] < 'A' || s[1] > 'Z' {
		return ""
	}
	return s
}
