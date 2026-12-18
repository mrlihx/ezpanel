package logview

import (
	"bytes"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"ezpanel/internal/localize"
)

const (
	DefaultMaxBytes       int64 = 1 << 20
	DefaultRecentMaxBytes int64 = 256 << 10
	DefaultRecentAge            = 24 * time.Hour
)

type Text struct {
	Path      string `json:"path"`
	Content   string `json:"content"`
	Size      int64  `json:"size"`
	Truncated bool   `json:"truncated"`
	Clearable bool   `json:"clearable"`
}

// 调用方只传服务器已确定的日志路径；禁止符号链接和设备文件。
func Open(path string, write bool) (*os.File, error) {
	flags := os.O_RDONLY
	if write {
		flags = os.O_WRONLY
	}
	f, err := os.OpenFile(path, flags|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		f.Close()
		return nil, localize.Error("error.log_is_not_a_normal_file")
	}
	return f, nil
}

func Read(path string) (Text, error) {
	return ReadRecent(path, 0, DefaultMaxBytes)
}

// ReadRecent reads at most maxBytes from the tail of path and, when maxAge > 0,
// filters timestamped lines to those within the last maxAge window.
// If the tail contains no recognizable timestamps, it returns the tail unchanged.
func ReadRecent(path string, maxAge time.Duration, maxBytes int64) (Text, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultRecentMaxBytes
	}
	out := Text{Path: path, Clearable: true}
	f, err := Open(path, false)
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return out, err
	}
	out.Size = info.Size()
	start := max(int64(0), out.Size-maxBytes)
	if _, err = f.Seek(start, io.SeekStart); err != nil {
		return out, err
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes))
	if err != nil {
		return out, err
	}
	out.Truncated = start > 0
	if start > 0 {
		if pos := bytes.IndexByte(data, '\n'); pos >= 0 {
			data = data[pos+1:]
		}
	}
	content := strings.ToValidUTF8(string(data), "")
	if maxAge > 0 && content != "" {
		filtered, dropped := filterRecentLines(content, time.Now().Add(-maxAge))
		content = filtered
		if dropped {
			out.Truncated = true
		}
	}
	out.Content = content
	return out, nil
}

// filterRecentLines keeps lines whose parsed timestamp is >= cutoff.
// Continuation lines without a timestamp inherit the preceding timestamped line's decision.
// If no line in the chunk has a recognizable timestamp, the input is returned as-is.
func filterRecentLines(content string, cutoff time.Time) (string, bool) {
	lines := strings.Split(content, "\n")
	hasTrailingNewline := len(lines) > 0 && lines[len(lines)-1] == ""
	if hasTrailingNewline {
		lines = lines[:len(lines)-1]
	}
	now := time.Now()
	loc := cutoff.Location()
	seenTimestamp := false
	keepCurrent := false
	dropped := false
	kept := make([]string, 0, len(lines))

	for _, line := range lines {
		if ts, ok := parseLogLineTime(line, now, loc); ok {
			seenTimestamp = true
			if !ts.Before(cutoff) {
				keepCurrent = true
				kept = append(kept, line)
			} else {
				keepCurrent = false
				dropped = true
			}
			continue
		}
		if seenTimestamp {
			if keepCurrent {
				kept = append(kept, line)
			} else {
				dropped = true
			}
		}
	}
	if !seenTimestamp {
		return content, false
	}
	if len(kept) == 0 {
		return "", dropped
	}
	res := strings.Join(kept, "\n")
	if hasTrailingNewline {
		res += "\n"
	}
	return res, dropped
}

var logTimeLayouts = []struct {
	length int
	layout string
	utc    bool
}{
	// RFC3339 / ISO8601 with timezone or Z
	{25, "2006-01-02T15:04:05-07:00", false},
	{20, "2006-01-02T15:04:05Z", true},
	{19, "2006-01-02T15:04:05", false},
	{19, "2006-01-02 15:04:05", false},
	{19, "2006/01/02 15:04:05", false},
	// PHP / Apache bracketed style: 18-Dec-2026 10:20:30
	{20, "02-Jan-2006 15:04:05", false},
	// Common log format: 18/Dec/2026:10:20:30
	{20, "02/Jan/2006:15:04:05", false},
}

func parseLogLineTime(line string, now time.Time, loc *time.Location) (time.Time, bool) {
	s := strings.TrimSpace(line)
	if len(s) < 15 {
		return time.Time{}, false
	}
	if s[0] == '[' {
		s = s[1:]
	}
	// Fast-path RFC3339Nano prefix (e.g. Docker logs, Go slog, MySQL 8)
	if len(s) >= 20 && s[4] == '-' && s[7] == '-' && s[10] == 'T' {
		token := s
		if idx := strings.IndexAny(token, " ]\t"); idx > 0 {
			token = token[:idx]
		}
		if ts, err := time.Parse(time.RFC3339Nano, token); err == nil {
			return ts, true
		}
	}
	// Structured slog style: time=2026-12-18T10:20:30...
	if strings.HasPrefix(s, "time=") {
		token := s[5:]
		if idx := strings.IndexAny(token, " \t"); idx > 0 {
			token = token[:idx]
		}
		if ts, err := time.Parse(time.RFC3339Nano, token); err == nil {
			return ts, true
		}
	}
	for _, spec := range logTimeLayouts {
		if len(s) < spec.length {
			continue
		}
		cand := s[:spec.length]
		var (
			ts  time.Time
			err error
		)
		if spec.utc {
			ts, err = time.Parse(spec.layout, cand)
		} else {
			ts, err = time.ParseInLocation(spec.layout, cand, loc)
		}
		if err == nil {
			return ts, true
		}
	}
	// Syslog format without year: "Dec 18 10:20:30" or "Dec  8 10:20:30"
	if len(s) >= 15 && s[3] == ' ' && s[6] == ' ' && s[9] == ':' && s[12] == ':' {
		if ts, err := time.ParseInLocation("Jan _2 15:04:05", s[:15], loc); err == nil {
			ts = ts.AddDate(now.Year(), 0, 0)
			if ts.After(now.Add(24 * time.Hour)) {
				ts = ts.AddDate(-1, 0, 0)
			}
			return ts, true
		}
	}
	return time.Time{}, false
}

func Clear(path string) error {
	f, err := Open(path, true)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Truncate(0)
}
