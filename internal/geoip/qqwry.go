package geoip

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"net/netip"
	"sort"
	"strings"

	"golang.org/x/text/encoding/simplifiedchinese"
)

const qqwryIndexSize = 7

type qqwryDB struct {
	records   []byte
	index     []byte
	digest    [sha256.Size]byte
	countries countryIndex
}

func parseQQWry(data []byte) (*qqwryDB, error) {
	if len(data) < 8+qqwryIndexSize {
		return nil, errors.New("QQWry 数据库不完整")
	}
	first := int(binary.LittleEndian.Uint32(data[:4]))
	last := int(binary.LittleEndian.Uint32(data[4:8]))
	if first < 8 || first > last || last != len(data)-qqwryIndexSize || (last-first)%qqwryIndexSize != 0 {
		return nil, errors.New("QQWry 索引无效")
	}
	var previousStart uint32
	for pos := first; pos <= last; pos += qqwryIndexSize {
		entry := data[pos : pos+qqwryIndexSize]
		start := binary.LittleEndian.Uint32(entry[:4])
		offset := qqwryOffset(entry[4:])
		if offset < 8 || offset+4 >= first || start > binary.LittleEndian.Uint32(data[offset:offset+4]) || pos > first && start <= previousStart {
			return nil, errors.New("QQWry 记录或索引无效")
		}
		previousStart = start
	}
	db := &qqwryDB{records: data[:first], index: data[first:], digest: sha256.Sum256(data)}
	var builder countryBuilder
	cache := make(map[int]Region)
	for i := 0; i < len(db.index); i += qqwryIndexSize {
		start := binary.LittleEndian.Uint32(db.index[i:])
		offset := qqwryOffset(db.index[i+4:])
		end := binary.LittleEndian.Uint32(db.records[offset:])
		// QQWry 以最后一个起始地址为准，后面的记录覆盖重叠部分。
		if i+qqwryIndexSize < len(db.index) {
			end = min(end, binary.LittleEndian.Uint32(db.index[i+qqwryIndexSize:])-1)
		}
		location := db.locationOffset(offset + 4)
		region, found := cache[location]
		if !found {
			text, _ := db.field(location)
			country, rest, _ := strings.Cut(text, "–")
			province, _, _ := strings.Cut(rest, "–")
			region = classifyCountry(country, province, "")
			cache[location] = region
		}
		if err := builder.add(qqwryIPv4(start), qqwryIPv4(end), region); err != nil {
			return nil, err
		}
	}
	db.countries = builder.finish()
	return db, nil
}

func qqwryIPv4(value uint32) netip.Addr {
	return netip.AddrFrom4([4]byte{byte(value >> 24), byte(value >> 16), byte(value >> 8), byte(value)})
}

func qqwryOffset(b []byte) int {
	return int(b[0]) | int(b[1])<<8 | int(b[2])<<16
}

func (db *qqwryDB) lookup(ip netip.Addr) Detail {
	octets := ip.As4()
	target := binary.BigEndian.Uint32(octets[:])
	index := sort.Search(len(db.index)/qqwryIndexSize, func(i int) bool {
		return binary.LittleEndian.Uint32(db.index[i*qqwryIndexSize:]) > target
	}) - 1
	if index < 0 {
		return Detail{}
	}
	offset := qqwryOffset(db.index[index*qqwryIndexSize+4:])
	if binary.LittleEndian.Uint32(db.records[offset:]) < target {
		return Detail{}
	}
	location, next := db.field(db.locationOffset(offset + 4))
	if location == "" || location == "CZ88.NET" || location == "未知" {
		return Detail{}
	}
	isp, _ := db.field(next)
	if isp == "CZ88.NET" {
		isp = ""
	}
	parts := strings.Split(location, "–")
	detail := Detail{Country: strings.TrimSpace(parts[0]), ISP: isp}
	if len(parts) > 1 {
		detail.Province = strings.TrimSpace(parts[1])
	}
	if len(parts) > 2 {
		detail.City = strings.TrimSpace(parts[2])
	}
	detail.Display = formatLocation(append(parts, isp))
	return detail
}

func (db *qqwryDB) locationOffset(offset int) int {
	// 0x01 指向一组地理位置和运营商，0x02 指向单个字段。
	if db.records[offset] == 1 {
		if offset+4 > len(db.records) {
			return 0
		}
		return qqwryOffset(db.records[offset+1:])
	}
	return offset
}

func (db *qqwryDB) field(offset int) (string, int) {
	if offset < 8 || offset >= len(db.records) {
		return "", 0
	}
	next := 0
	if db.records[offset] == 1 || db.records[offset] == 2 {
		if offset+4 > len(db.records) {
			return "", 0
		}
		next = offset + 4
		offset = qqwryOffset(db.records[offset+1:])
		if offset < 8 || offset >= len(db.records) || db.records[offset] == 1 || db.records[offset] == 2 {
			return "", next
		}
	}
	// 地理位置和运营商是短字符串，限制扫描范围以拒绝畸形记录。
	data := db.records[offset:min(offset+1024, len(db.records))]
	end := bytes.IndexByte(data, 0)
	if end < 0 {
		return "", next
	}
	if next == 0 {
		next = offset + end + 1
	}
	decoded, err := simplifiedchinese.GBK.NewDecoder().Bytes(data[:end])
	if err != nil {
		return "", next
	}
	return strings.TrimSpace(string(decoded)), next
}
