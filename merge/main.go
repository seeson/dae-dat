package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/v2fly/v2ray-core/v5/app/router/routercommon"
	"google.golang.org/protobuf/proto"
)

type domainEntry struct {
	kind  string // suffix, full, keyword
	value string
}

type category struct {
	code    string
	source  string
	domains []domainEntry
	ips     []string
	ports   []string
}

type categoryManifest struct {
	Code    string `json:"code"`
	Source  string `json:"source"`
	Domains int    `json:"domains"`
	IPs     int    `json:"ips"`
	Ports   int    `json:"ports"`
}

type manifest struct {
	Schema        int                `json:"schema"`
	Source        string             `json:"source"`
	GeneratedAt   string             `json:"generated_at"`
	Upstream      map[string]string  `json:"upstream_sha256"`
	Outputs       map[string]string  `json:"output_sha256"`
	Categories    []categoryManifest `json:"categories"`
	ExcludedPorts []string           `json:"excluded_ports"`
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "error: "+format+"\n", args...)
	os.Exit(1)
}

func sha256File(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func dedupDomains(in []domainEntry) []domainEntry {
	seen := make(map[domainEntry]struct{}, len(in))
	out := make([]domainEntry, 0, len(in))
	for _, e := range in {
		if _, ok := seen[e]; ok {
			continue
		}
		seen[e] = struct{}{}
		out = append(out, e)
	}
	return out
}

func parseList(path string) ([]domainEntry, []string, []string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, nil, err
	}
	var domains []domainEntry
	var ips []string
	var ports []string
	for lineNo, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if idx := strings.IndexByte(line, '#'); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}
		if line == "" {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) < 2 {
			return nil, nil, nil, fmt.Errorf("%s:%d: malformed rule %q", path, lineNo+1, line)
		}
		kind := strings.ToUpper(strings.TrimSpace(parts[0]))
		value := strings.TrimSpace(parts[1])
		switch kind {
		case "DOMAIN-SUFFIX":
			domains = append(domains, domainEntry{kind: "suffix", value: strings.ToLower(value)})
		case "DOMAIN":
			domains = append(domains, domainEntry{kind: "full", value: strings.ToLower(value)})
		case "DOMAIN-KEYWORD":
			domains = append(domains, domainEntry{kind: "keyword", value: strings.ToLower(value)})
		case "IP-CIDR", "IP-CIDR6":
			ips = append(ips, strings.ToLower(value))
		case "SRC-PORT", "DST-PORT":
			ports = append(ports, kind+","+value)
		default:
			return nil, nil, nil, fmt.Errorf("%s:%d: unsupported rule type %q: %s", path, lineNo+1, kind, line)
		}
	}
	return domains, ips, ports, nil
}

func dedupeIPs(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, cidr := range in {
		p, err := netip.ParsePrefix(cidr)
		if err != nil {
			fail("invalid CIDR %q: %v", cidr, err)
		}
		cidr = p.Masked().String()
		if _, ok := seen[cidr]; ok {
			continue
		}
		seen[cidr] = struct{}{}
		out = append(out, cidr)
	}
	return out
}

func checkOverlap(cats []category) {
	domainOwners := make(map[domainEntry]string)
	ipOwners := make(map[string]string)
	for _, c := range cats {
		for _, d := range c.domains {
			if owner, ok := domainOwners[d]; ok {
				fail("domain overlap %s / %s: %s:%s", owner, c.code, d.kind, d.value)
			}
			domainOwners[d] = c.code
		}
		for _, cidr := range c.ips {
			if owner, ok := ipOwners[cidr]; ok {
				fail("IP overlap %s / %s: %s", owner, c.code, cidr)
			}
			ipOwners[cidr] = c.code
		}
	}
}

func buildGeosite(upstream []byte, cats []category) ([]byte, error) {
	var list routercommon.GeoSiteList
	if err := proto.Unmarshal(upstream, &list); err != nil {
		return nil, fmt.Errorf("unmarshal geosite.dat: %w", err)
	}
	existing := make(map[string]struct{}, len(list.Entry))
	for _, entry := range list.Entry {
		existing[entry.CountryCode] = struct{}{}
	}
	for _, c := range cats {
		if _, ok := existing[c.code]; ok {
			return nil, fmt.Errorf("geosite code %q already exists in upstream", c.code)
		}
		entry := &routercommon.GeoSite{CountryCode: c.code}
		for _, d := range c.domains {
			var typ routercommon.Domain_Type
			switch d.kind {
			case "suffix":
				typ = routercommon.Domain_RootDomain
			case "full":
				typ = routercommon.Domain_Full
			case "keyword":
				typ = routercommon.Domain_Plain
			default:
				return nil, fmt.Errorf("unknown domain kind %q", d.kind)
			}
			entry.Domain = append(entry.Domain, &routercommon.Domain{Type: typ, Value: d.value})
		}
		list.Entry = append(list.Entry, entry)
	}
	return proto.Marshal(&list)
}

func buildGeoIP(upstream []byte, cats []category) ([]byte, error) {
	var list routercommon.GeoIPList
	if err := proto.Unmarshal(upstream, &list); err != nil {
		return nil, fmt.Errorf("unmarshal geoip.dat: %w", err)
	}
	existing := make(map[string]struct{}, len(list.Entry))
	for _, entry := range list.Entry {
		existing[entry.CountryCode] = struct{}{}
	}
	for _, c := range cats {
		if len(c.ips) == 0 {
			continue
		}
		if _, ok := existing[c.code]; ok {
			return nil, fmt.Errorf("geoip code %q already exists in upstream", c.code)
		}
		entry := &routercommon.GeoIP{CountryCode: c.code}
		for _, raw := range c.ips {
			prefix, err := netip.ParsePrefix(raw)
			if err != nil {
				return nil, fmt.Errorf("invalid CIDR %q: %w", raw, err)
			}
			prefix = prefix.Masked()
			addr := prefix.Addr()
			var ipBytes []byte
			if addr.Is4() {
				ip4 := addr.As4()
				ipBytes = ip4[:]
			} else {
				ip16 := addr.As16()
				ipBytes = ip16[:]
			}
			entry.Cidr = append(entry.Cidr, &routercommon.CIDR{
				Ip:     ipBytes,
				Prefix: uint32(prefix.Bits()),
			})
		}
		list.Entry = append(list.Entry, entry)
	}
	return proto.Marshal(&list)
}

func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func main() {
	geositeIn := flag.String("geosite-in", "", "upstream Loyalsoldier geosite.dat")
	geoipIn := flag.String("geoip-in", "", "upstream Loyalsoldier geoip.dat")
	listsDir := flag.String("lists-dir", "", "directory containing Custom_Direct.list, etc.")
	extraDir := flag.String("extra-dir", "", "optional directory containing EXTRA-*.list rule sets")
	outDir := flag.String("out-dir", "", "output directory")
	sourceRepo := flag.String("source-repo", "", "source repository label")
	sourceSHA := flag.String("source-sha", "", "source commit")
	flag.Parse()

	if *geositeIn == "" || *geoipIn == "" || *listsDir == "" || *outDir == "" {
		fail("required: -geosite-in -geoip-in -lists-dir -out-dir")
	}
	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		fail("create output dir: %v", err)
	}

	specs := []struct {
		code string
		file string
	}{
		{"CUSTOM-DIRECT", "Custom_Direct.list"},
		{"CUSTOM-PROXY", "Custom_Proxy.list"},
		{"CUSTOM-GAME", "Custom_Game.list"},
		{"CUSTOM-UNLOCK", "Custom_Unlock.list"},
	}

	cats := make([]category, 0, len(specs))
	for _, spec := range specs {
		path := filepath.Join(*listsDir, spec.file)
		domains, ips, ports, err := parseList(path)
		if err != nil {
			fail("%v", err)
		}
		cats = append(cats, category{
			code:    spec.code,
			source:  spec.file,
			domains: dedupDomains(domains),
			ips:     dedupeIPs(ips),
			ports:   ports,
		})
	}
	checkOverlap(cats)

	if *extraDir != "" {
		entries, err := os.ReadDir(*extraDir)
		if err != nil {
			fail("read extra rules dir: %v", err)
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".list") {
				continue
			}
			code := strings.TrimSuffix(entry.Name(), ".list")
			path := filepath.Join(*extraDir, entry.Name())
			domains, ips, ports, err := parseList(path)
			if err != nil {
				fail("%v", err)
			}
			cats = append(cats, category{
				code:    code,
				source:  entry.Name(),
				domains: dedupDomains(domains),
				ips:     dedupeIPs(ips),
				ports:   ports,
			})
		}
	}

	upstreamGeosite, err := os.ReadFile(*geositeIn)
	if err != nil {
		fail("read upstream geosite: %v", err)
	}
	upstreamGeoIP, err := os.ReadFile(*geoipIn)
	if err != nil {
		fail("read upstream geoip: %v", err)
	}

	mergedGeosite, err := buildGeosite(upstreamGeosite, cats)
	if err != nil {
		fail("%v", err)
	}
	mergedGeoIP, err := buildGeoIP(upstreamGeoIP, cats)
	if err != nil {
		fail("%v", err)
	}

	outGeosite := filepath.Join(*outDir, "geosite.dat")
	outGeoIP := filepath.Join(*outDir, "geoip.dat")
	if err := writeFile(outGeosite, mergedGeosite); err != nil {
		fail("write geosite: %v", err)
	}
	if err := writeFile(outGeoIP, mergedGeoIP); err != nil {
		fail("write geoip: %v", err)
	}

	geositeHash, _ := sha256File(outGeosite)
	geoIPHash, _ := sha256File(outGeoIP)
	upstreamGeositeHash, _ := sha256File(*geositeIn)
	upstreamGeoIPHash, _ := sha256File(*geoipIn)

	m := manifest{
		Schema:      1,
		Source:      *sourceRepo + "@" + *sourceSHA,
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Upstream: map[string]string{
			"geosite.dat": upstreamGeositeHash,
			"geoip.dat":   upstreamGeoIPHash,
		},
		Outputs: map[string]string{
			"geosite.dat": geositeHash,
			"geoip.dat":   geoIPHash,
		},
		Categories:    make([]categoryManifest, 0, len(cats)),
		ExcludedPorts: make([]string, 0),
	}
	for _, c := range cats {
		m.Categories = append(m.Categories, categoryManifest{
			Code:    c.code,
			Source:  c.source,
			Domains: len(c.domains),
			IPs:     len(c.ips),
			Ports:   len(c.ports),
		})
		m.ExcludedPorts = append(m.ExcludedPorts, c.ports...)
	}
	sort.Slice(m.Categories, func(i, j int) bool { return m.Categories[i].Code < m.Categories[j].Code })

	manifestData, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		fail("marshal manifest: %v", err)
	}
	manifestData = append(manifestData, '\n')
	if err := writeFile(filepath.Join(*outDir, "manifest.json"), manifestData); err != nil {
		fail("write manifest: %v", err)
	}

	sums := fmt.Sprintf("%s  geosite.dat\n%s  geoip.dat\n", geositeHash, geoIPHash)
	if err := writeFile(filepath.Join(*outDir, "sha256sums.txt"), []byte(sums)); err != nil {
		fail("write sha256sums: %v", err)
	}
	for name, hash := range map[string]string{"geosite.dat": geositeHash, "geoip.dat": geoIPHash} {
		line := fmt.Sprintf("%s  %s\n", hash, name)
		if err := writeFile(filepath.Join(*outDir, name+".sha256sum"), []byte(line)); err != nil {
			fail("write %s.sha256sum: %v", name, err)
		}
	}

	fmt.Printf("merged geosite.dat: %d bytes, %d categories\n", len(mergedGeosite), len(cats))
	fmt.Printf("merged geoip.dat:   %d bytes, %d categories with IPs\n", len(mergedGeoIP), countIPCats(cats))
	for _, c := range m.Categories {
		fmt.Printf("  %-16s domains=%-5d ips=%-4d ports=%d\n", c.Code, c.Domains, c.IPs, c.Ports)
	}
	if len(m.ExcludedPorts) > 0 {
		fmt.Printf("note: ports are not in dat files: %s\n", strings.Join(m.ExcludedPorts, ", "))
	}
}

func countIPCats(cats []category) int {
	n := 0
	for _, c := range cats {
		if len(c.ips) > 0 {
			n++
		}
	}
	return n
}
