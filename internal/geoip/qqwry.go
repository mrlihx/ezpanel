package geoip

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"io"
	"net/netip"
	"os"
	"sort"
	"strings"

	"golang.org/x/text/encoding/simplifiedchinese"

	"ezpanel/internal/localize"
)

const qqwryIndexSize = 7

type qqwryDB struct {
	file      *os.File
	first     int64
	count     int
	digest    [sha256.Size]byte
	countries countryIndex
}

func (db *qqwryDB) Close() error {
	if db == nil || db.file == nil {
		return nil
	}
	err := db.file.Close()
	db.file = nil
	return err
}

func openQQWry(path string) (*qqwryDB, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	db, err := openQQWryFile(file, info.Size(), nil)
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	return db, nil
}

func openQQWryFile(file *os.File, size int64, precomputedDigest *[sha256.Size]byte) (*qqwryDB, error) {
	if size < 8+qqwryIndexSize {
		return nil, localize.Error("error.qqwry_database_incomplete")
	}
	if size > qqwryMaxSize {
		return nil, localize.Error("error.qqwry_database_exceeding_size_limit")
	}
	var header [8]byte
	if _, err := io.ReadFull(io.NewSectionReader(file, 0, 8), header[:]); err != nil {
		return nil, err
	}
	first := int64(binary.LittleEndian.Uint32(header[:4]))
	last := int64(binary.LittleEndian.Uint32(header[4:8]))
	if first < 8 || first > last || last != size-qqwryIndexSize || (last-first)%qqwryIndexSize != 0 {
		return nil, localize.Error("error.invalid_qqwry_index")
	}

	var digest [sha256.Size]byte
	if precomputedDigest != nil {
		digest = *precomputedDigest
	} else {
		hasher := sha256.New()
		buf := make([]byte, 32<<10)
		if _, err := io.CopyBuffer(hasher, io.NewSectionReader(file, 0, size), buf); err != nil {
			return nil, err
		}
		copy(digest[:], hasher.Sum(nil))
	}

	count := int((last-first)/qqwryIndexSize) + 1
	db := &qqwryDB{
		file:   file,
		first:  first,
		count:  count,
		digest: digest,
	}

	indexReader := bufio.NewReaderSize(io.NewSectionReader(file, first, int64(count)*qqwryIndexSize), 64<<10)
	var builder countryBuilder
	cache := make(map[int64]Region)
	var entry [qqwryIndexSize]byte
	var nextEntry [qqwryIndexSize]byte
	var recHeader [8]byte
	var previousStart uint32

	if _, err := io.ReadFull(indexReader, entry[:]); err != nil {
		return nil, err
	}
	for i := 0; i < count; i++ {
		start := binary.LittleEndian.Uint32(entry[:4])
		offset := int64(qqwryOffset(entry[4:]))
		if offset < 8 || offset+4 >= first || (i > 0 && start <= previousStart) {
			return nil, localize.Error("error.invalid_qqwry_record_or_index")
		}
		if _, err := io.ReadFull(io.NewSectionReader(file, offset, 8), recHeader[:]); err != nil {
			return nil, localize.Error("error.invalid_qqwry_record_or_index")
		}
		end := binary.LittleEndian.Uint32(recHeader[:4])
		if start > end {
			return nil, localize.Error("error.invalid_qqwry_record_or_index")
		}
		previousStart = start

		if i+1 < count {
			if _, err := io.ReadFull(indexReader, nextEntry[:]); err != nil {
				return nil, err
			}
			// QQWry 以最后一个起始地址为准，后面的记录覆盖重叠部分。
			nextStart := binary.LittleEndian.Uint32(nextEntry[:4])
			if nextStart > 0 {
				end = min(end, nextStart-1)
			}
		}

		location := offset + 4
		if recHeader[4] == 1 {
			location = int64(qqwryOffset(recHeader[5:8]))
		}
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
		entry = nextEntry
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

func (db *qqwryDB) readEntry(i int) (uint32, int64, bool) {
	if i < 0 || i >= db.count {
		return 0, 0, false
	}
	var entry [qqwryIndexSize]byte
	if n, err := db.file.ReadAt(entry[:], db.first+int64(i)*qqwryIndexSize); n != qqwryIndexSize && err != nil {
		return 0, 0, false
	}
	return binary.LittleEndian.Uint32(entry[:4]), int64(qqwryOffset(entry[4:])), true
}

func (db *qqwryDB) lookup(ip netip.Addr) Detail {
	if db == nil || db.file == nil || db.count == 0 {
		return Detail{}
	}
	octets := ip.As4()
	target := binary.BigEndian.Uint32(octets[:])
	index := sort.Search(db.count, func(i int) bool {
		start, _, ok := db.readEntry(i)
		return !ok || start > target
	}) - 1
	if index < 0 {
		return Detail{}
	}
	_, offset, ok := db.readEntry(index)
	if !ok || offset < 8 || offset+8 > db.first {
		return Detail{}
	}
	var recHeader [8]byte
	if n, err := db.file.ReadAt(recHeader[:], offset); n < 8 && err != nil {
		return Detail{}
	}
	if binary.LittleEndian.Uint32(recHeader[:4]) < target {
		return Detail{}
	}
	locOffset := offset + 4
	if recHeader[4] == 1 {
		locOffset = int64(qqwryOffset(recHeader[5:8]))
	}
	location, next := db.field(locOffset)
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

func (db *qqwryDB) field(offset int64) (string, int64) {
	if offset < 8 || offset >= db.first {
		return "", 0
	}
	var buf [1024]byte
	maxRead := min(int64(len(buf)), db.first-offset)
	n, err := db.file.ReadAt(buf[:maxRead], offset)
	if n <= 0 && err != nil {
		return "", 0
	}
	data := buf[:n]
	var next int64
	if data[0] == 1 || data[0] == 2 {
		if n < 4 {
			return "", 0
		}
		next = offset + 4
		offset = int64(qqwryOffset(data[1:4]))
		if offset < 8 || offset >= db.first {
			return "", next
		}
		maxRead = min(int64(len(buf)), db.first-offset)
		n, err = db.file.ReadAt(buf[:maxRead], offset)
		if n <= 0 && err != nil {
			return "", next
		}
		data = buf[:n]
		if data[0] == 1 || data[0] == 2 {
			return "", next
		}
	}
	end := bytes.IndexByte(data, 0)
	if end < 0 {
		return "", next
	}
	if next == 0 {
		next = offset + int64(end) + 1
	}
	decoded, err := simplifiedchinese.GBK.NewDecoder().Bytes(data[:end])
	if err != nil {
		return "", next
	}
	return strings.TrimSpace(string(decoded)), next
}
