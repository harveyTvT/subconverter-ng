package geo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Jungley8/subconverter-ng/internal/proxy"
)

const (
	defaultBaseURL   = "https://ipinfo.io"
	annotateBudget   = 20 * time.Second
	requestTimeout   = 8 * time.Second
	successTTL       = 24 * time.Hour
	failureTTL       = 2 * time.Minute
	lookupParallel   = 8
	batchChunk       = 1000
	maxResponseBytes = 1 << 20
)

// Options configures one ipinfo.io lookup. Zero values use the public
// unauthenticated API. BaseURL, HTTPClient, and LookupIP exist so tests can
// avoid the network.
type Options struct {
	Token   string // optional ipinfo.io token; sent as Authorization: Bearer
	Proxy   string // http(s) or socks5 upstream proxy; empty uses the environment
	BaseURL string
	Timeout time.Duration

	HTTPClient *http.Client
	LookupIP   func(ctx context.Context, host string) ([]net.IP, error)
}

// Annotate sets Proxy.Country on every node from ipinfo.io.
//
// A public IP is queried (hostnames are resolved here first). A private
// address becomes CountryLAN. A failed lookup becomes CountryUnknown. The
// conversion is never failed: a quota error or a timeout still leaves every
// node with a country code so it can be grouped.
func Annotate(ctx context.Context, nodes []*proxy.Proxy, opts Options) {
	if len(nodes) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, annotateBudget)
	defer cancel()

	byHost := map[string][]*proxy.Proxy{}
	var hosts []string
	for _, n := range nodes {
		if n == nil {
			continue
		}
		host := normalizeHost(n.Server)
		if _, ok := byHost[host]; !ok {
			hosts = append(hosts, host)
		}
		byHost[host] = append(byHost[host], n)
	}

	type pending struct {
		host string
		ip   string
	}
	var queued []pending
	resolved := map[string]string{}
	var public, private, unknown int

	for _, host := range hosts {
		ip, preset := classify(ctx, host, opts)
		if preset != "" {
			resolved[host] = preset
			if preset == CountryLAN {
				private += len(byHost[host])
			} else {
				unknown += len(byHost[host])
			}
			continue
		}
		queued = append(queued, pending{host: host, ip: ip})
	}

	if len(queued) > 0 {
		ips := make([]string, 0, len(queued))
		seenIP := map[string]bool{}
		for _, q := range queued {
			if !seenIP[q.ip] {
				seenIP[q.ip] = true
				ips = append(ips, q.ip)
			}
		}
		countries := newClient(opts).countries(ctx, ips)
		for _, q := range queued {
			code := countries[q.ip]
			if code == "" {
				code = CountryUnknown
			}
			resolved[q.host] = code
			switch code {
			case CountryLAN:
				private += len(byHost[q.host])
			case CountryUnknown:
				unknown += len(byHost[q.host])
			default:
				public += len(byHost[q.host])
			}
		}
		slog.Info("ipinfo country lookup",
			"nodes", public+private+unknown,
			"public", public,
			"private", private,
			"unknown", unknown,
			"queries", len(ips),
		)
	}

	for host, list := range byHost {
		code := resolved[host]
		if code == "" {
			code = CountryUnknown
		}
		for _, n := range list {
			n.Country = code
		}
	}
}

// classify decides whether host needs an ipinfo query.
// preset is non-empty when the country is already known (private, or unresolvable).
func classify(ctx context.Context, host string, opts Options) (ip, preset string) {
	if host == "" {
		return "", CountryUnknown
	}
	switch host {
	case "localhost", "localhost.localdomain":
		return "", CountryLAN
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		addr = addr.Unmap()
		if !isPublic(addr) {
			return "", CountryLAN
		}
		return addr.String(), ""
	}
	lookup := opts.LookupIP
	if lookup == nil {
		lookup = func(ctx context.Context, host string) ([]net.IP, error) {
			return net.DefaultResolver.LookupIP(ctx, "ip", host)
		}
	}
	ips, err := lookup(ctx, host)
	if err != nil || len(ips) == 0 {
		return "", CountryUnknown
	}
	addr, ok := firstPublic(ips)
	if !ok {
		return "", CountryLAN
	}
	return addr.String(), ""
}

func normalizeHost(server string) string {
	host := strings.TrimSpace(server)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.Unmap().String()
	}
	return strings.TrimSuffix(strings.ToLower(host), ".")
}

func firstPublic(ips []net.IP) (netip.Addr, bool) {
	var v6 netip.Addr
	var has6 bool
	for _, ip := range ips {
		addr, ok := netip.AddrFromSlice(ip)
		if !ok {
			continue
		}
		addr = addr.Unmap()
		if !isPublic(addr) {
			continue
		}
		if addr.Is4() {
			return addr, true
		}
		if !has6 {
			v6, has6 = addr, true
		}
	}
	return v6, has6
}

func isPublic(addr netip.Addr) bool {
	addr = addr.Unmap()
	if !addr.IsValid() ||
		addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsUnspecified() ||
		addr == netip.AddrFrom4([4]byte{255, 255, 255, 255}) {
		return false
	}
	// Carrier-grade NAT and the documentation ranges ipinfo reports as bogons.
	if cgnatPrefix.Contains(addr) ||
		thisHostPrefix.Contains(addr) ||
		benchPrefix.Contains(addr) ||
		testnet1.Contains(addr) ||
		testnet2.Contains(addr) ||
		testnet3.Contains(addr) ||
		ipv6Doc.Contains(addr) {
		return false
	}
	return true
}

var (
	cgnatPrefix    = netip.MustParsePrefix("100.64.0.0/10")
	thisHostPrefix = netip.MustParsePrefix("0.0.0.0/8")
	benchPrefix    = netip.MustParsePrefix("198.18.0.0/15")
	testnet1       = netip.MustParsePrefix("192.0.2.0/24")
	testnet2       = netip.MustParsePrefix("198.51.100.0/24")
	testnet3       = netip.MustParsePrefix("203.0.113.0/24")
	ipv6Doc        = netip.MustParsePrefix("2001:db8::/32")
)

type cacheEntry struct {
	country string
	until   time.Time
}

var (
	cacheMu sync.Mutex
	cache   = map[string]cacheEntry{}
)

func resetCache() {
	cacheMu.Lock()
	cache = map[string]cacheEntry{}
	cacheMu.Unlock()
}

func cacheGet(key string) (string, bool) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	e, ok := cache[key]
	if !ok || time.Now().After(e.until) {
		return "", false
	}
	return e.country, true
}

func cachePut(key, country string, ttl time.Duration) {
	cacheMu.Lock()
	cache[key] = cacheEntry{country: country, until: time.Now().Add(ttl)}
	cacheMu.Unlock()
}

type lookupClient struct {
	base      string
	token     string
	http      *http.Client
	cacheK    string
	timeout   time.Duration
	closeIdle func()
}

// sharedTransport is reused when no per-request proxy is set, so a busy
// server does not leak a Transport per conversion.
var sharedTransport = &http.Transport{
	Proxy:               http.ProxyFromEnvironment,
	ForceAttemptHTTP2:   true,
	MaxIdleConns:        16,
	IdleConnTimeout:     90 * time.Second,
	TLSHandshakeTimeout: 5 * time.Second,
}

func newClient(opts Options) *lookupClient {
	base := strings.TrimRight(opts.BaseURL, "/")
	if base == "" {
		base = defaultBaseURL
	}
	timeout := requestTimeout
	if opts.Timeout > 0 {
		timeout = opts.Timeout
	}
	hc := opts.HTTPClient
	var closeIdle func()
	if hc == nil {
		tr := sharedTransport
		if strings.TrimSpace(opts.Proxy) != "" {
			tr = transport(opts.Proxy)
			closeIdle = tr.CloseIdleConnections
		}
		hc = &http.Client{
			Timeout:       timeout,
			Transport:     tr,
			CheckRedirect: sameHostRedirect,
		}
	}
	return &lookupClient{
		base: base, token: strings.TrimSpace(opts.Token), http: hc, cacheK: base,
		timeout: timeout, closeIdle: closeIdle,
	}
}

func transport(proxy string) *http.Transport {
	tr := &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		ForceAttemptHTTP2:   true,
		MaxIdleConns:        8,
		IdleConnTimeout:     30 * time.Second,
		TLSHandshakeTimeout: 5 * time.Second,
	}
	proxy = strings.TrimSpace(proxy)
	if proxy == "" {
		return tr
	}
	pu, err := url.Parse(proxy)
	if err != nil {
		slog.Warn("ipinfo proxy ignored", "error", err)
		return tr
	}
	if strings.EqualFold(pu.Scheme, "socks5h") {
		pu.Scheme = "socks5"
	}
	switch strings.ToLower(pu.Scheme) {
	case "http", "https", "socks5":
		tr.Proxy = http.ProxyURL(pu)
	default:
		slog.Warn("ipinfo proxy ignored", "scheme", pu.Scheme)
	}
	return tr
}

func sameHostRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 3 {
		return errors.New("ipinfo: too many redirects")
	}
	if req.URL.Host != via[0].URL.Host {
		return errors.New("ipinfo: refused redirect to a different host")
	}
	return nil
}

func (c *lookupClient) countries(ctx context.Context, ips []string) map[string]string {
	if c.closeIdle != nil {
		defer c.closeIdle()
	}
	out := make(map[string]string, len(ips))
	var missing []string
	for _, ip := range ips {
		if v, ok := cacheGet(c.cacheK + "\x00" + ip); ok {
			out[ip] = v
			continue
		}
		missing = append(missing, ip)
	}
	if len(missing) == 0 || ctx.Err() != nil {
		for _, ip := range missing {
			out[ip] = CountryUnknown
		}
		return out
	}

	got, fallback := c.batch(ctx, missing)
	if fallback {
		got = c.each(ctx, missing)
	}
	for _, ip := range missing {
		code := got[ip]
		if code == "" {
			code = CountryUnknown
		}
		// A cancelled request must not pin "?" for a day.
		if ctx.Err() == nil {
			ttl := successTTL
			if code == CountryUnknown {
				ttl = failureTTL
			}
			cachePut(c.cacheK+"\x00"+ip, code, ttl)
		}
		out[ip] = code
	}
	return out
}

// batch queries ipinfo's batch endpoint. fallback is true when the caller
// should try one-IP lookups instead (the batch API is not available on every
// unauthenticated plan).
func (c *lookupClient) batch(ctx context.Context, ips []string) (map[string]string, bool) {
	if len(ips) < 2 {
		return nil, true
	}
	out := map[string]string{}
	for start := 0; start < len(ips); start += batchChunk {
		end := start + batchChunk
		if end > len(ips) {
			end = len(ips)
		}
		chunk := ips[start:end]
		body, err := json.Marshal(chunk)
		if err != nil {
			return nil, true
		}
		var raw map[string]json.RawMessage
		status, err := c.do(ctx, http.MethodPost, c.base+"/batch", body, &raw)
		if err != nil || status != http.StatusOK || !batchUsable(raw, chunk) {
			// A bad token fails the same way one IP at a time. Don't multiply it.
			// A 200 body of {"error":"API token required"} is not a result map;
			// the per-IP endpoint still answers without a token.
			if status == http.StatusUnauthorized || status == http.StatusForbidden {
				return nil, false
			}
			return nil, true
		}
		for _, ip := range chunk {
			out[ip] = countryFromRaw(raw[ip])
		}
	}
	return out, false
}

func (c *lookupClient) each(ctx context.Context, ips []string) map[string]string {
	out := make(map[string]string, len(ips))
	var mu sync.Mutex
	sem := make(chan struct{}, lookupParallel)
	var wg sync.WaitGroup
	for _, ip := range ips {
		if ctx.Err() != nil {
			mu.Lock()
			out[ip] = CountryUnknown
			mu.Unlock()
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(ip string) {
			defer wg.Done()
			defer func() { <-sem }()
			var body struct {
				Country string `json:"country"`
				Bogon   bool   `json:"bogon"`
			}
			status, err := c.do(ctx, http.MethodGet, c.base+"/"+ip+"/json", nil, &body)
			code := CountryUnknown
			if err == nil && status == http.StatusOK {
				code = countryFromFields(body.Country, body.Bogon)
			}
			mu.Lock()
			out[ip] = code
			mu.Unlock()
		}(ip)
	}
	wg.Wait()
	return out
}

func (c *lookupClient) do(ctx context.Context, method, rawURL string, body []byte, dest any) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, r)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "subconverter-ng")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, nil
	}
	if dest != nil && len(payload) > 0 {
		if err := json.Unmarshal(payload, dest); err != nil {
			return resp.StatusCode, err
		}
	}
	return resp.StatusCode, nil
}

// batchUsable reports whether raw is a map of the requested IPs.
// ipinfo's unauthenticated /batch answers HTTP 200 with {"error":"..."}.
func batchUsable(raw map[string]json.RawMessage, ips []string) bool {
	if len(raw) == 0 {
		return false
	}
	if _, ok := raw["error"]; ok {
		for _, ip := range ips {
			if _, found := raw[ip]; found {
				return true
			}
		}
		return false
	}
	return true
}

func countryFromRaw(raw json.RawMessage) string {
	if len(raw) == 0 {
		return CountryUnknown
	}
	var body struct {
		Country string `json:"country"`
		Bogon   bool   `json:"bogon"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return CountryUnknown
	}
	return countryFromFields(body.Country, body.Bogon)
}

func countryFromFields(country string, bogon bool) string {
	if code := normalizeCountry(country); code != "" {
		return code
	}
	if bogon {
		return CountryLAN
	}
	return CountryUnknown
}
