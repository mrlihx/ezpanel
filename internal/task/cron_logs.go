package task

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"ezpanel/internal/logview"
	"ezpanel/internal/store"
)

const logHeaderPrefix = "# log offset: "
const logHeaderSize = len(logHeaderPrefix) + 20 + 1

func (m *Manager) CronLogPath(id string) string {
	return filepath.Join(m.cfg.DataDir(), "task-logs", "cron-"+id+".log")
}

func sharedLog(row store.Task) bool {
	return strings.HasPrefix(filepath.Base(row.LogPath), "cron-")
}

func logBase(file *os.File) (int64, error) {
	var header [logHeaderSize]byte
	if _, err := file.ReadAt(header[:], 0); err != nil {
		return 0, err
	}
	return strconv.ParseInt(string(header[len(logHeaderPrefix):logHeaderSize-1]), 10, 64)
}

// 共享日志的字节位置从首次写入开始计数。清理旧记录时只更新文件头的起点。
func openCronLog(path string) (*os.File, int64, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0600)
	if err != nil {
		return nil, 0, err
	}
	end, err := file.Seek(0, io.SeekEnd)
	if err == nil && end == 0 {
		if _, err = fmt.Fprintf(file, logHeaderPrefix+"%020d\n", 0); err == nil {
			return file, 0, nil
		}
	} else if err == nil {
		var base int64
		if base, err = logBase(file); err == nil {
			return file, base + end - int64(logHeaderSize), nil
		}
	}
	file.Close()
	return nil, 0, err
}

// 删除任务记录后按文件回收。调用方持有计划任务锁，整理期间不会开始新的执行。
func (m *Manager) CleanupLogFile(path string) error {
	if path == "" {
		return nil
	}
	var remaining struct {
		Total    int64
		LogStart int64
		Running  int64
	}
	if err := m.db.Model(&store.Task{}).Where("log_path = ?", path).
		Select("COUNT(*) AS total, COALESCE(MIN(log_start), 0) AS log_start, COUNT(CASE WHEN status = 'running' THEN 1 END) AS running").
		Scan(&remaining).Error; err != nil {
		return err
	}
	if remaining.Total == 0 {
		if err := os.Remove(path); !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if remaining.Running > 0 || remaining.LogStart == 0 || !strings.HasPrefix(filepath.Base(path), "cron-") {
		return nil
	}
	src, err := os.Open(path)
	if err != nil {
		return err
	}
	defer src.Close()
	base, err := logBase(src)
	if err != nil || remaining.LogStart <= base {
		return err
	}
	if _, err = src.Seek(remaining.LogStart-base+int64(logHeaderSize), io.SeekStart); err != nil {
		return err
	}

	next, err := os.CreateTemp(filepath.Dir(path), ".cron-log-")
	if err != nil {
		return err
	}
	defer os.Remove(next.Name())
	if _, err = fmt.Fprintf(next, logHeaderPrefix+"%020d\n", remaining.LogStart); err == nil {
		_, err = io.Copy(next, src)
	}
	if err = errors.Join(err, next.Close()); err != nil {
		return err
	}
	return os.Rename(next.Name(), path)
}

// ReadLogTail 只读取本次执行的末尾，避免一个大任务占满历史日志响应。
func ReadLogTail(row store.Task, limit int64) (logview.Text, error) {
	text := logview.Text{Path: row.LogPath, Clearable: true}
	file, section, err := logSection(row)
	if err != nil {
		return text, err
	}
	defer file.Close()
	text.Size = section.Size()
	offset := max(0, text.Size-limit)
	data, err := io.ReadAll(io.NewSectionReader(section, offset, text.Size-offset))
	if err != nil {
		return text, err
	}
	content := string(data)
	text.Truncated = offset > 0
	if text.Truncated {
		var b [1]byte
		if _, err := section.ReadAt(b[:], offset-1); err != nil {
			return text, err
		}
		if b[0] != '\n' {
			_, content, _ = strings.Cut(content, "\n")
		}
	}
	if !strings.HasSuffix(content, "\n") {
		if pos := strings.LastIndexByte(content, '\n'); pos >= 0 {
			content = content[:pos+1]
		} else if row.Status == "running" {
			content = ""
		}
	}
	text.Content = strings.ToValidUTF8(content, "�")
	return text, nil
}
