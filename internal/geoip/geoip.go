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

	"github.com/lionsoul2014/ip2region/binding/golang/xdb"
	maxminddb "github.com/oschwald/maxminddb-golang/v2"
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

// Open 优先加载已有库，后台下载期间面板可以继续提供查询。
func Open(parent context.Context, dir string, qqwryEnabled func() bool) func() {
	var updated [2]time.Time
	downloadDir := filepath.Join(dir, "managed")
	for i, source := range xdbFiles {
		for _, root := range []string{downloadDir, dir} {
			path := filepath.Join(root, source.name)
			reader, err := openXDB(path, source.version)
			if err == nil {
				databases.Lock()
				databases.xdb[i] = reader
				databases.Unlock()
				if root == downloadDir {
					if info, err := os.Stat(path); err == nil {
						updated[i] = info.ModTime()
					}
				}
				break
			}
			if !errors.Is(err, os.ErrNotExist) {
				slog.Warn("无法打开 IP 归属地数据库", "path", path, "error", err)
			}
		}
	}
	for _, name := range []string{"GeoIP2-City.mmdb", "GeoLite2-City.mmdb", "GeoIP2-Country.mmdb", "GeoLite2-Country.mmdb"} {
		path := filepath.Join(dir, name)
		reader, err := maxminddb.Open(path)
		if err == nil {
			countries, err := readMMDBCountries(reader)
			if err != nil {
				slog.Warn("无法读取 MaxMind 地域网段", "path", path, "error", err)
			}
			databases.Lock()
			databases.mmdb = reader
			databases.mmdbCountries = countries
			databases.Unlock()
			break
		}
		if !errors.Is(err, os.ErrNotExist) {
			slog.Warn("无法打开 IP 归属地数据库", "path", path, "error", err)
		}
	}

	var qqwry *qqwryDB
	if qqwryEnabled() {
		path := filepath.Join(downloadDir, "qqwry.dat")
		var err error
		qqwry, err = openQQWry(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			slog.Warn("无法打开纯真 QQWry", "path", path, "error", err)
		}
	}

	ctx, cancel := context.WithCancel(parent)
	databases.Lock()
	databases.qqwry = qqwry
	databases.qqwryEnabled = qqwryEnabled
	databases.Unlock()
	notifyRegionChange()
	debug.FreeOSMemory()
	var workers sync.WaitGroup
	workers.Go(func() { updateDatabases(ctx, downloadDir, updated) })
	workers.Go(func() { updateQQWry(ctx, downloadDir, qqwryEnabled) })
	return func() {
		cancel()
		workers.Wait()
		databases.Lock()
		defer databases.Unlock()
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
		return nil, errors.New("数据库 IP 版本与文件名不一致")
	}
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if header.StartIndexPtr < xdb.XdbBufferMinBytes || header.EndIndexPtr < header.StartIndexPtr ||
		int64(header.EndIndexPtr)+int64(version.SegmentIndexSize) > info.Size() {
		return nil, errors.New("数据库索引不完整")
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
	return lookupDetail(value, true)
}

// LookupDefault 为面板更新选择保留原有的数据来源。
func LookupDefault(value string) Detail {
	return lookupDetail(value, false)
}

func lookupDetail(value string, usePreferred bool) Detail {
	ip, err := netip.ParseAddr(value)
	if err != nil {
		return Detail{}
	}
	ip = ip.Unmap()
	switch {
	case ip.IsLoopback():
		return Detail{Country: "本机", Province: "本机", Display: "本机"}
	case ip.IsPrivate(), ip.IsLinkLocalUnicast():
		return Detail{Country: "内网", Province: "内网", Display: "内网"}
	case !ip.IsGlobalUnicast():
		return Detail{}
	}

	databases.RLock()
	defer databases.RUnlock()
	mmdbReader := databases.mmdb
	xdbReader := databases.xdb[1]
	if ip.Is4() {
		xdbReader = databases.xdb[0]
		if usePreferred && databases.qqwry != nil && databases.qqwryEnabled() {
			if detail := databases.qqwry.lookup(ip); detail.Display != "" {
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
			country := strings.TrimSpace(record.Country.Names.display())
			var province string
			if len(record.Subdivisions) > 0 {
				province = strings.TrimSpace(record.Subdivisions[0].Names.display())
			}
			city := strings.TrimSpace(record.City.Names.display())
			parts := []string{country}
			for _, subdivision := range record.Subdivisions {
				parts = append(parts, subdivision.Names.display())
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
	if len(parts) > 1 && len(parts[len(parts)-1]) == 2 {
		parts = parts[:len(parts)-1]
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
