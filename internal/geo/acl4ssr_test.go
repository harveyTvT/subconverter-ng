package geo

import "testing"

func TestStampName_ACL4SSRRegions(t *testing.T) {
	cases := []struct {
		code string
		name string
		want string
	}{
		{"US", "bwg-us-01.harvey.pub", "美国 bwg-us-01.harvey.pub"},
		{"US", "美国 洛杉矶", "美国 洛杉矶"},
		{"US", "US-01", "US-01"},
		{"JP", "dm-jp-02.harvey.pub", "日本 dm-jp-02.harvey.pub"},
		{"JP", "东京 01", "东京 01"},
		{"KR", "ncck-kr-01.harvey.pub", "韩国 ncck-kr-01.harvey.pub"},
		{"HK", "hk-01", "hk-01"},
		{"HK", "node-1", "香港 node-1"},
		{"TW", "tw-01", "台湾 tw-01"},
		{"SG", "sg-1", "新加坡 sg-1"},
		{"NL", "c37s5", "荷兰 c37s5"},
		{"NL", "荷兰 c37s5", "荷兰 c37s5"},
		{"AM", "node", "AM node"},
		{"TH", "node", "泰国 node"},
		{CountryLAN, "home", "home"},
		{CountryUnknown, "x", "x"},
	}
	for _, tc := range cases {
		if got := StampName(tc.code, tc.name); got != tc.want {
			t.Errorf("StampName(%s, %q) = %q, want %q", tc.code, tc.name, got, tc.want)
		}
	}
}

func TestNodeKeyword_DoesNotStealAnotherRegion(t *testing.T) {
	for code, name := range names {
		kw := NodeKeyword(code)
		if kw == "" {
			t.Errorf("%s keyword is empty", code)
		}
		for region, re := range acl4ssrPattern {
			if region == code {
				continue
			}
			if re.MatchString(kw) {
				t.Errorf("keyword %q for %s (%s) also matches %s", kw, code, name, region)
			}
		}
	}
}
