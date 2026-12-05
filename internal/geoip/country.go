package geoip

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"net/netip"
	"os"
	"sort"
	"strings"
	"sync/atomic"

	"github.com/lionsoul2014/ip2region/binding/golang/xdb"
	maxminddb "github.com/oschwald/maxminddb-golang/v2"

	"ezpanel/internal/localize"
)

type Region uint8

const (
	RegionUnknown Region = iota
	RegionMainland
	RegionOverseas
)

type regionBoundary struct {
	start  [16]byte
	region Region
}

type countryIndex []regionBoundary

var regionRevision atomic.Uint64
var regionChanges = make(chan struct{}, 1)

func RegionRevision() uint64         { return regionRevision.Load() }
func RegionChanges() <-chan struct{} { return regionChanges }

func notifyRegionChange() {
	regionRevision.Add(1)
	select {
	case regionChanges <- struct{}{}:
	default:
	}
}

func classifyCountry(country, province, iso string) Region {
	country = strings.TrimSpace(country)
	switch country {
	case "", "0", "CZ88.NET", "未知", "局域网", "内网", "本机", "保留地址", "Reserved", "Private", "Unknown":
		if iso != "" && iso != "0" && iso != "ZZ" {
			if iso == "CN" {
				return RegionMainland
			}
			return RegionOverseas
		}
		return RegionUnknown
	}
	switch iso {
	case "HK", "MO", "TW":
		return RegionOverseas
	}
	switch strings.TrimSpace(province) {
	case "香港", "香港特别行政区", "澳门", "澳门特别行政区", "台湾", "台湾省", "Hong Kong", "Macau", "Macao", "Taiwan":
		return RegionOverseas
	}
	if iso == "CN" || country == "中国" || country == "中国大陆" || country == "China" {
		return RegionMainland
	}
	return RegionOverseas
}

func (index *countryIndex) appendBoundary(start [16]byte, region Region) {
	if len(*index) == 0 || (*index)[len(*index)-1].region != region {
		*index = append(*index, regionBoundary{start, region})
	}
}

type countryBuilder struct {
	index countryIndex
	next  netip.Addr
}

func (b *countryBuilder) add(first, last netip.Addr, region Region) error {
	if first.Compare(last) > 0 || len(b.index) != 0 && (!b.next.IsValid() || first.Compare(b.next) < 0) {
		return localize.Error("error.invalid_order_of_subdivision_to_the_basement")
	}
	if b.next.IsValid() && first.Compare(b.next) > 0 {
		b.index.appendBoundary(b.next.As16(), RegionUnknown)
	}
	b.index.appendBoundary(first.As16(), region)
	b.next = last.Next()
	return nil
}

func (b *countryBuilder) finish() countryIndex {
	if b.next.IsValid() {
		b.index.appendBoundary(b.next.As16(), RegionUnknown)
	}
	return b.index
}

func readXDBCountries(file *os.File, size int64, header *xdb.Header, version *xdb.Version) (countryIndex, error) {
	if size > xdbMaxDownload {
		return nil, localize.Error("error.ip_belongs_to_a_reservoir_that_exceeds")
	}
	indexLen := int64(header.EndIndexPtr) - int64(header.StartIndexPtr) + int64(version.SegmentIndexSize)
	if indexLen <= 0 || int64(header.StartIndexPtr)+indexLen > size {
		return nil, localize.Error("error.xdb_index_range_invalid")
	}
	reader := bufio.NewReaderSize(io.NewSectionReader(file, int64(header.StartIndexPtr), indexLen), 64<<10)
	var builder countryBuilder
	doubleWidth := version.Bytes * 2
	cache := make(map[uint32]Region)
	var entryBuf [64]byte
	entry := entryBuf[:version.SegmentIndexSize]
	var textBuf [1024]byte

	for offset := int64(0); offset < indexLen; offset += int64(version.SegmentIndexSize) {
		if _, err := io.ReadFull(reader, entry); err != nil {
			return nil, err
		}
		length := int(binary.LittleEndian.Uint16(entry[doubleWidth:]))
		ptr := binary.LittleEndian.Uint32(entry[doubleWidth+2:])
		if int64(ptr)+int64(length) > size {
			return nil, localize.Error("error.xdb_place_of_attribution_records_crossing_border")
		}
		region, found := cache[ptr]
		if !found && length > 0 {
			raw := textBuf[:0]
			if length <= len(textBuf) {
				raw = textBuf[:length]
			} else {
				raw = make([]byte, length)
			}
			if _, err := io.ReadFull(io.NewSectionReader(file, int64(ptr), int64(length)), raw); err != nil {
				return nil, err
			}
			text := string(raw)
			parts := strings.Split(text, "|")
			province, iso := "", ""
			if tail := parts[len(parts)-1]; len(tail) == 2 && tail[0] >= 'A' && tail[0] <= 'Z' && tail[1] >= 'A' && tail[1] <= 'Z' {
				iso = tail
				parts = parts[:len(parts)-1]
			}
			country := ""
			if len(parts) > 0 {
				country = parts[0]
			}
			if len(parts) >= 5 {
				province = parts[2]
			} else if len(parts) >= 2 {
				province = parts[1]
			}
			region = classifyCountry(country, province, iso)
			cache[ptr] = region
		}
		var first, last netip.Addr
		if version == xdb.IPv4 {
			first = netip.AddrFrom4([4]byte{entry[3], entry[2], entry[1], entry[0]})
			last = netip.AddrFrom4([4]byte{entry[7], entry[6], entry[5], entry[4]})
		} else {
			first = netip.AddrFrom16([16]byte(entry[:16]))
			last = netip.AddrFrom16([16]byte(entry[16:32]))
		}
		if err := builder.add(first, last, region); err != nil {
			return nil, err
		}
	}
	return builder.finish(), nil
}

func readMMDBCountries(reader *maxminddb.Reader) ([2]countryIndex, error) {
	var builders [2]countryBuilder
	cache := make(map[uintptr]Region)
	for result := range reader.Networks() {
		if err := result.Err(); err != nil {
			return [2]countryIndex{}, err
		}
		prefix := result.Prefix()
		first := prefix.Addr()
		family, bytes := 1, 16
		var last netip.Addr
		addr := first.As16()
		if first.Is4() {
			family, bytes = 0, 4
			copy(addr[:4], addr[12:])
		}
		for n := prefix.Bits(); n < bytes*8; n++ {
			addr[n/8] |= 1 << (7 - n%8)
		}
		if family == 0 {
			last = netip.AddrFrom4([4]byte(addr[:4]))
		} else {
			last = netip.AddrFrom16(addr)
		}
		region, found := cache[result.Offset()]
		if !found {
			var country struct {
				Names names  `maxminddb:"names"`
				ISO   string `maxminddb:"iso_code"`
			}
			if err := result.DecodePath(&country, "country"); err != nil {
				return [2]countryIndex{}, err
			}
			region = classifyCountry(country.Names.display(), "", country.ISO)
			cache[result.Offset()] = region
		}
		if err := builders[family].add(first, last, region); err != nil {
			return [2]countryIndex{}, err
		}
	}
	return [2]countryIndex{builders[0].finish(), builders[1].finish()}, nil
}

func countrySources() (sources [2][3]countryIndex) {
	databases.RLock()
	defer databases.RUnlock()
	if databases.qqwry != nil && databases.qqwryEnabled() {
		sources[0][0] = databases.qqwry.countries
	}
	for i := range sources {
		sources[i][1] = databases.mmdbCountries[i]
		if databases.xdb[i] != nil {
			sources[i][2] = databases.xdb[i].countries
		}
	}
	return sources
}

func RegionOf(value string) Region {
	ip, err := netip.ParseAddr(strings.TrimSpace(value))
	if err != nil {
		return RegionUnknown
	}
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return RegionUnknown
	}
	family := 1
	if ip.Is4() {
		family = 0
	}
	target := ip.As16()
	for _, index := range countrySources()[family] {
		i := sort.Search(len(index), func(i int) bool { return bytes.Compare(index[i].start[:], target[:]) > 0 }) - 1
		if i >= 0 && index[i].region != RegionUnknown {
			return index[i].region
		}
	}
	return RegionUnknown
}

// RegionIndex 输出 OpenResty 使用的双栈索引，数据库间的优先级只在生成时合并一次。
func RegionIndex() []byte {
	sources := countrySources()
	v4 := mergeCountries(netip.IPv4Unspecified().As16(), sources[0])
	v6 := mergeCountries(netip.IPv6Unspecified().As16(), sources[1])
	data := make([]byte, 0, 4+len(v4)*8+len(v6)*20)
	data = binary.LittleEndian.AppendUint32(data, uint32(len(v4)))
	for _, item := range v4 {
		data = binary.LittleEndian.AppendUint32(data, binary.BigEndian.Uint32(item.start[12:16]))
		data = append(data, byte(item.region), 0, 0, 0)
	}
	for _, item := range v6 {
		for i := 0; i < 16; i += 4 {
			data = binary.LittleEndian.AppendUint32(data, binary.BigEndian.Uint32(item.start[i:i+4]))
		}
		data = append(data, byte(item.region), 0, 0, 0)
	}
	return data
}

func mergeCountries(start [16]byte, sources [3]countryIndex) countryIndex {
	var out countryIndex
	var states [3]Region
	valid := true
	for valid {
		var next [16]byte
		hasNext := false
		region := RegionUnknown
		for i, index := range sources {
			if len(index) > 0 && index[0].start == start {
				states[i] = index[0].region
				index, sources[i] = index[1:], index[1:]
			}
			if region == RegionUnknown {
				region = states[i]
			}
			if len(index) > 0 && (!hasNext || bytes.Compare(index[0].start[:], next[:]) < 0) {
				next = index[0].start
				hasNext = true
			}
		}
		out.appendBoundary(start, region)
		start = next
		valid = hasNext
	}
	return out
}
