package geoip

import (
	"bytes"
	"context"
	"encoding/binary"
	"net/netip"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

func encodeGBK(t *testing.T, s string) []byte {
	t.Helper()
	b, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(s))
	if err != nil {
		t.Fatalf("encode gbk %q: %v", s, err)
	}
	return append(b, 0)
}

func putOffset24(buf []byte, v int) {
	buf[0] = byte(v)
	buf[1] = byte(v >> 8)
	buf[2] = byte(v >> 16)
}

func buildTestQQWry(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	buf.Write(make([]byte, 8)) // placeholder header

	// Shared ISP string at offset 8 for 0x02 redirect testing.
	ispOffset := buf.Len()
	buf.Write(encodeGBK(t, "电信"))

	// Record 1: 1.0.0.0 - 1.0.0.255 -> 中国–广东–深圳, 电信
	rec1Offset := buf.Len()
	var end1 [4]byte
	binary.LittleEndian.PutUint32(end1[:], 0x010000FF)
	buf.Write(end1[:])
	buf.Write(encodeGBK(t, "中国–广东–深圳"))
	buf.WriteByte(2)
	var p [3]byte
	putOffset24(p[:], ispOffset)
	buf.Write(p[:])

	// Record 2: 8.8.8.0 - 8.8.8.255 -> 美国, Google (inline strings)
	rec2Offset := buf.Len()
	var end2 [4]byte
	binary.LittleEndian.PutUint32(end2[:], 0x080808FF)
	buf.Write(end2[:])
	buf.Write(encodeGBK(t, "美国"))
	buf.Write(encodeGBK(t, "Google"))

	// Record 3: 8.8.9.0 - 8.8.9.255 -> 0x01 redirect to rec2's location+isp
	rec3Offset := buf.Len()
	var end3 [4]byte
	binary.LittleEndian.PutUint32(end3[:], 0x080809FF)
	buf.Write(end3[:])
	buf.WriteByte(1)
	putOffset24(p[:], rec2Offset+4)
	buf.Write(p[:])

	firstIndex := buf.Len()
	writeIndex := func(start uint32, recOffset int) {
		var entry [qqwryIndexSize]byte
		binary.LittleEndian.PutUint32(entry[:4], start)
		putOffset24(entry[4:], recOffset)
		buf.Write(entry[:])
	}
	writeIndex(0x01000000, rec1Offset)
	writeIndex(0x08080800, rec2Offset)
	lastIndex := buf.Len()
	writeIndex(0x08080900, rec3Offset)

	out := buf.Bytes()
	binary.LittleEndian.PutUint32(out[0:4], uint32(firstIndex))
	binary.LittleEndian.PutUint32(out[4:8], uint32(lastIndex))
	return out
}

func TestQQWryOpenAndLookup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "qqwry.dat")
	if err := os.WriteFile(path, buildTestQQWry(t), 0600); err != nil {
		t.Fatalf("write qqwry: %v", err)
	}

	db, err := openQQWry(path)
	if err != nil {
		t.Fatalf("openQQWry failed: %v", err)
	}
	defer db.Close()

	d1 := db.lookup(netip.MustParseAddr("1.0.0.1"))
	if d1.Country != "中国" || d1.Province != "广东" || d1.City != "深圳" || d1.ISP != "电信" {
		t.Fatalf("unexpected lookup 1.0.0.1: %+v", d1)
	}

	d2 := db.lookup(netip.MustParseAddr("8.8.8.8"))
	if d2.Country != "美国" || d2.ISP != "Google" {
		t.Fatalf("unexpected lookup 8.8.8.8: %+v", d2)
	}

	d3 := db.lookup(netip.MustParseAddr("8.8.9.9"))
	if d3.Country != "美国" || d3.ISP != "Google" {
		t.Fatalf("unexpected lookup 8.8.9.9 (0x01 redirect): %+v", d3)
	}

	if d4 := db.lookup(netip.MustParseAddr("2.2.2.2")); d4.Display != "" {
		t.Fatalf("expected empty detail for missing range, got %+v", d4)
	}

	databases.Lock()
	prevQQWry := databases.qqwry
	prevEnabled := databases.qqwryEnabled
	databases.qqwry = db
	databases.qqwryEnabled = func() bool { return true }
	databases.Unlock()
	defer func() {
		databases.Lock()
		databases.qqwry = prevQQWry
		databases.qqwryEnabled = prevEnabled
		databases.Unlock()
	}()

	if r := RegionOf("1.0.0.42"); r != RegionMainland {
		t.Fatalf("expected RegionMainland for 1.0.0.42, got %v", r)
	}
	if r := RegionOf("8.8.8.8"); r != RegionOverseas {
		t.Fatalf("expected RegionOverseas for 8.8.8.8, got %v", r)
	}
	if idx := RegionIndex(); len(idx) < 4 {
		t.Fatalf("expected non-empty RegionIndex, got len=%d", len(idx))
	}
}

func TestOpenKeepsActiveReaderUntilReplacementIsValid(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	enabled := func() bool { return true }
	first, broken, replacement := t.TempDir(), t.TempDir(), t.TempDir()
	for dir, data := range map[string][]byte{
		first: buildTestQQWry(t), broken: []byte("invalid"), replacement: buildTestQQWry(t),
	} {
		managed := filepath.Join(dir, "managed")
		if err := os.Mkdir(managed, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(managed, "qqwry.dat"), data, 0600); err != nil {
			t.Fatal(err)
		}
	}

	closeFirst := Open(ctx, first, enabled)
	defer closeFirst()
	old := databases.qqwry
	if old == nil {
		t.Fatal("expected the first reader to be open")
	}
	closeBroken := Open(ctx, broken, enabled)
	defer closeBroken()
	closeFirst()
	if databases.qqwry != old || RegionOf("8.8.8.8") != RegionOverseas {
		t.Fatal("an invalid database or stale close interrupted active queries")
	}

	closeReplacement := Open(ctx, replacement, enabled)
	defer closeReplacement()
	closeBroken()
	if databases.qqwry == nil || databases.qqwry == old || old.file != nil {
		t.Fatal("the validated replacement must take over and close the old reader")
	}
	closeReplacement()
	if databases.qqwry != nil {
		t.Fatal("closing the active session must release its reader")
	}
}
