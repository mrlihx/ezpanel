package geoip

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"ezpanel/internal/localize"

	"github.com/lionsoul2014/ip2region/binding/golang/xdb"
	maxminddb "github.com/oschwald/maxminddb-golang/v2"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

type xdbReader struct {
	mu        sync.Mutex
	createdAt uint32
	countries countryIndex
	*xdb.Searcher
}

var databases struct {
	sync.RWMutex
	xdb           [2]*xdbReader
	mmdb          *maxminddb.Reader
	mmdbCountries [2]countryIndex
	qqwry         *qqwryDB
	qqwryEnabled  func() bool
}

var xdbFiles = []struct {
	name    string
	version *xdb.Version
}{
	{"ip2region_v4.xdb", xdb.IPv4},
	{"ip2region_v6.xdb", xdb.IPv6},
}

type geoSession struct {
	cancel  context.CancelFunc
	workers sync.WaitGroup
}

var lifecycle struct {
	sync.Mutex
	active *geoSession
}

// Open 优先加载已有库，后台下载期间面板可以继续提供查询。
func Open(parent context.Context, dir string, qqwryEnabled func() bool) func() {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	if previous := lifecycle.active; previous != nil {
		previous.cancel()
		previous.workers.Wait()
	}
	var replacements [2]*xdbReader
	var updated [2]time.Time
	downloadDir := filepath.Join(dir, "managed")
	for i, source := range xdbFiles {
		for _, root := range []string{downloadDir, dir} {
			path := filepath.Join(root, source.name)
			reader, err := openXDB(path, source.version)
			if err == nil {
				replacements[i] = reader
				if root == downloadDir {
					if info, err := os.Stat(path); err == nil {
						updated[i] = info.ModTime()
					}
				}
				break
			}
			if !errors.Is(err, os.ErrNotExist) {
				slog.Warn("runtime.could_not_open_ip_attribute_database", "path", path, "error", err)
			}
		}
	}
	var mmdb *maxminddb.Reader
	var mmdbCountries [2]countryIndex
	for _, name := range []string{"GeoIP2-City.mmdb", "GeoLite2-City.mmdb", "GeoIP2-Country.mmdb", "GeoLite2-Country.mmdb"} {
		path := filepath.Join(dir, name)
		reader, err := maxminddb.Open(path)
		if err == nil {
			countries, err := readMMDBCountries(reader)
			if err != nil {
				slog.Warn("runtime.unable_to_read_maxmind_geographical_segment", "path", path, "error", err)
				_ = reader.Close()
				continue
			}
			mmdb, mmdbCountries = reader, countries
			break
		}
		if !errors.Is(err, os.ErrNotExist) {
			slog.Warn("runtime.could_not_open_ip_attribute_database", "path", path, "error", err)
		}
	}

	var qqwry *qqwryDB
	if qqwryEnabled != nil && qqwryEnabled() {
		path := filepath.Join(downloadDir, "qqwry.dat")
		var err error
		qqwry, err = openQQWry(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			slog.Warn("runtime.could_not_open_purityqqwry", "path", path, "error", err)
		}
	}

	ctx, cancel := context.WithCancel(parent)
	session := &geoSession{cancel: cancel}
	lifecycle.active = session
	databases.Lock()
	for i, reader := range replacements {
		if reader != nil {
			if old := databases.xdb[i]; old != nil {
				old.Close()
			}
			databases.xdb[i] = reader
		}
	}
	if mmdb != nil {
		if old := databases.mmdb; old != nil {
			_ = old.Close()
		}
		databases.mmdb, databases.mmdbCountries = mmdb, mmdbCountries
	}
	if qqwry != nil || qqwryEnabled == nil {
		if old := databases.qqwry; old != nil {
			_ = old.Close()
		}
		databases.qqwry = qqwry
	}
	databases.qqwryEnabled = qqwryEnabled
	databases.Unlock()
	notifyRegionChange()
	debug.FreeOSMemory()
	session.workers.Go(func() { updateDatabases(ctx, downloadDir, updated) })
	if qqwryEnabled != nil {
		session.workers.Go(func() { updateQQWry(ctx, downloadDir, qqwryEnabled) })
	}
	return func() {
		lifecycle.Lock()
		defer lifecycle.Unlock()
		if lifecycle.active != session {
			return
		}
		session.cancel()
		session.workers.Wait()
		lifecycle.active = nil
		databases.Lock()
		if databases.qqwry != nil {
			_ = databases.qqwry.Close()
		}
		databases.qqwry, databases.qqwryEnabled = nil, nil
		for i, reader := range databases.xdb {
			if reader != nil {
				reader.Close()
				databases.xdb[i] = nil
			}
		}
		if databases.mmdb != nil {
			_ = databases.mmdb.Close()
			databases.mmdb = nil
		}
		databases.mmdbCountries = [2]countryIndex{}
		databases.Unlock()
		notifyRegionChange()
	}
}

func openXDB(path string, version *xdb.Version) (*xdbReader, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	reader, err := readXDB(file, version)
	if err != nil {
		file.Close()
		return nil, err
	}
	return reader, nil
}

func readXDB(file *os.File, version *xdb.Version) (*xdbReader, error) {
	if err := xdb.Verify(file); err != nil {
		return nil, err
	}
	header, err := xdb.LoadHeader(file)
	if err != nil {
		return nil, err
	}
	if header.IPVersion != 0 && header.IPVersion != version.Id ||
		header.Version == xdb.Structure20 && version == xdb.IPv6 {
		return nil, localize.Error("error.database_ip_version_does_not_match_file")
	}
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if header.StartIndexPtr < xdb.XdbBufferMinBytes || header.EndIndexPtr < header.StartIndexPtr ||
		int64(header.EndIndexPtr)+int64(version.SegmentIndexSize) > info.Size() {
		return nil, localize.Error("error.database_index_incomplete")
	}
	countries, err := readXDBCountries(file, info.Size(), header, version)
	if err != nil {
		return nil, err
	}
	index, err := xdb.LoadVectorIndex(file)
	if err != nil {
		return nil, err
	}
	reader, err := xdb.NewWithReader(version, file, index, nil)
	if err != nil {
		return nil, err
	}
	return &xdbReader{createdAt: header.CreatedAt, countries: countries, Searcher: reader}, nil
}

type names map[string]string

func (n names) display() string {
	if n["zh-CN"] != "" {
		return n["zh-CN"]
	}
	return n["en"]
}

func (n names) displayFor(locale localize.Locale) string {
	if locale == localize.English && n["en"] != "" {
		return n["en"]
	}
	return n.display()
}

type Detail struct {
	Country  string `json:"country"`
	Province string `json:"province"`
	City     string `json:"city"`
	ISP      string `json:"isp"`
	Display  string `json:"display"`
}

func Location(value string) string {
	return LookupDetail(value).Display
}

func LookupDetail(value string) Detail {
	return lookupDetail(value, true, localize.Chinese)
}

// LookupDefault 为面板更新选择保留原有的数据来源。
func LookupDefault(value string) Detail {
	return lookupDetail(value, false, localize.Chinese)
}

// LocationFor 保留所选 IP 库，优先显示其英文名称或可确定的英文国家名。
func LocationFor(value string, locale localize.Locale) string {
	return lookupDetail(value, true, locale).Display
}

func lookupDetail(value string, usePreferred bool, locale localize.Locale) Detail {
	ip, err := netip.ParseAddr(value)
	if err != nil {
		return Detail{}
	}
	ip = ip.Unmap()
	switch {
	case ip.IsLoopback():
		name := locale.Render(localize.New("panel.local_host"))
		return Detail{Country: name, Province: name, Display: name}
	case ip.IsPrivate(), ip.IsLinkLocalUnicast():
		name := locale.Render(localize.New("panel.private_network"))
		return Detail{Country: name, Province: name, Display: name}
	case !ip.IsGlobalUnicast():
		return Detail{}
	}

	databases.RLock()
	defer databases.RUnlock()
	mmdbReader := databases.mmdb
	xdbReader := databases.xdb[1]
	if ip.Is4() {
		xdbReader = databases.xdb[0]
		if usePreferred && databases.qqwry != nil && databases.qqwryEnabled != nil && databases.qqwryEnabled() {
			if detail := databases.qqwry.lookup(ip); detail.Display != "" {
				if locale == localize.English {
					detail.Country = englishPlace(detail.Country)
					parts := strings.Fields(detail.Display)
					for i := range parts {
						parts[i] = englishPlace(parts[i])
					}
					detail.Display = strings.Join(parts, " ")
				}
				return detail
			}
		}
	}

	if mmdbReader != nil {
		var record struct {
			Country struct {
				Names names `maxminddb:"names"`
			} `maxminddb:"country"`
			Subdivisions []struct {
				Names names `maxminddb:"names"`
			} `maxminddb:"subdivisions"`
			City struct {
				Names names `maxminddb:"names"`
			} `maxminddb:"city"`
		}
		result := mmdbReader.Lookup(ip)
		if result.Found() && result.Decode(&record) == nil {
			country := strings.TrimSpace(record.Country.Names.displayFor(locale))
			var province string
			if len(record.Subdivisions) > 0 {
				province = strings.TrimSpace(record.Subdivisions[0].Names.displayFor(locale))
			}
			city := strings.TrimSpace(record.City.Names.displayFor(locale))
			parts := []string{country}
			for _, subdivision := range record.Subdivisions {
				parts = append(parts, subdivision.Names.displayFor(locale))
			}
			if location := formatLocation(append(parts, city)); location != "" {
				return Detail{
					Country:  country,
					Province: province,
					City:     city,
					Display:  location,
				}
			}
		}
	}

	if xdbReader == nil {
		return Detail{}
	}
	xdbReader.mu.Lock()
	region, err := xdbReader.Search(ip.AsSlice())
	xdbReader.mu.Unlock()
	if err != nil {
		return Detail{}
	}
	parts := strings.Split(region, "|")
	// XDB 末尾的 ISO 国家代码已有中文国家名，无需重复显示。
	iso := ""
	if len(parts) > 1 && len(parts[len(parts)-1]) == 2 {
		iso = parts[len(parts)-1]
		parts = parts[:len(parts)-1]
	}
	if locale == localize.English && len(parts) > 0 {
		for i := range parts {
			parts[i] = englishPlace(parts[i])
		}
		if region, err := language.ParseRegion(iso); err == nil && region.IsCountry() {
			if name := display.English.Regions().Name(region); name != "" {
				parts[0] = name
			}
		}
	}
	cleanPart := func(idx int) string {
		if idx >= len(parts) {
			return ""
		}
		v := strings.TrimSpace(parts[idx])
		if v == "0" {
			return ""
		}
		return v
	}
	// ip2region 标准格式: 国家|区域|省份|城市|ISP (部分库无区域列)
	var country, province, city, isp string
	if len(parts) >= 5 {
		country = cleanPart(0)
		province = cleanPart(2)
		city = cleanPart(3)
		isp = cleanPart(4)
	} else {
		country = cleanPart(0)
		province = cleanPart(1)
		city = cleanPart(2)
		isp = cleanPart(3)
	}
	return Detail{
		Country:  country,
		Province: province,
		City:     city,
		ISP:      isp,
		Display:  formatLocation(parts),
	}
}

var countryRegions = func() map[string]language.Region {
	chinese := display.SimplifiedChinese.Regions()
	result := map[string]language.Region{}
	for a := byte('A'); a <= 'Z'; a++ {
		for b := byte('A'); b <= 'Z'; b++ {
			region, err := language.ParseRegion(string([]byte{a, b}))
			if err == nil && region.IsCountry() {
				if source := chinese.Name(region); source != "" {
					result[source] = region
				}
			}
		}
	}
	return result
}()

var placeCodes = map[string]string{
	"中国大陆":    "geo.mainland_china",
	"内网":      "panel.private_network",
	"台湾省":     "geo.taiwan_province",
	"局域网":     "geo.lan",
	"澳门特别行政区": "geo.macao_sar",
	"香港特别行政区": "geo.hong_kong_sar",
	"保留地址":    "geo.reserved_address",
	"未知":      "geo.unknown",
	"本机":      "panel.local_host",
}

func englishPlace(name string) string {
	if region, ok := countryRegions[name]; ok {
		return display.English.Regions().Name(region)
	}
	return localize.English.Label(placeCodes[name], name)
}

func formatLocation(parts []string) string {
	unique := parts[:0]
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" && part != "0" && (len(unique) == 0 || unique[len(unique)-1] != part) {
			unique = append(unique, part)
		}
	}
	return strings.Join(unique, " ")
}
