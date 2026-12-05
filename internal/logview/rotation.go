package logview

import (
	"errors"
	"os"
	"time"
)

// RotateCollectorLog 换文件后请求写入端重新打开日志，旧文件留给采集端读完。
func RotateCollectorLog(path string, maxSize int64, reopen func() error) error {
	marker := path + ".reload"
	if _, err := os.Stat(marker); errors.Is(err, os.ErrNotExist) {
		info, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.Size() < maxSize {
			return nil
		}
		if err := os.WriteFile(marker, nil, 0600); err != nil {
			return err
		}
		rotated := path + "." + time.Now().UTC().Format("20060102T150405.000000000")
		if err := os.Rename(path, rotated); err != nil {
			return errors.Join(err, os.Remove(marker))
		}
	} else if err != nil {
		return err
	}

	// 工作进程继承旧日志句柄。平滑重载让新进程打开新文件，采集端继续读取旧文件。
	if err := reopen(); err != nil {
		return err
	}
	return os.Remove(marker)
}
