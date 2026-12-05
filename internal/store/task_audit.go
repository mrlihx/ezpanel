package store

import (
	"encoding/json"
	"errors"
	"ezpanel/internal/localize"

	"gorm.io/gorm"
)

type taskAuditKey struct {
	taskID string
	phase  string
}

// QueueTaskAudit 与任务状态使用同一个 SQLite 事务。
func QueueTaskAudit(tx *gorm.DB, entry OpLog) error {
	record, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	return tx.Exec("INSERT INTO task_audit_queue (record) VALUES (?)", string(record)).Error
}

// FlushTaskAudits 仅在事务提交后发送，失败时保留记录供下次重试。
func FlushTaskAudits(db *gorm.DB) error {
	s := opLogStoreFor(db)
	if s == nil {
		return nil
	}
	s.flushMu.Lock()
	defer s.flushMu.Unlock()

	var pending []struct {
		ID     uint64
		Record string
	}
	if err := db.Table("task_audit_queue").Order("id").Find(&pending).Error; err != nil {
		return err
	}
	if len(pending) == 0 {
		return nil
	}
	var last uint64
	var flushErr error
	s.mu.Lock()
	s.ensureLoadedLocked()
	for _, row := range pending {
		var entry OpLog
		if flushErr = json.Unmarshal([]byte(row.Record), &entry); flushErr != nil {
			break
		}
		if entry.TaskID == nil {
			flushErr = localize.Error("error.invalid_task_audit_record")
			break
		}
		key := taskAuditKey{*entry.TaskID, entry.Phase}
		if _, exists := s.taskAudits[key]; !exists {
			if flushErr = s.appendLocked(&entry); flushErr != nil {
				break
			}
		}
		last = row.ID
	}
	if last != 0 && s.appendFile != nil {
		if err := s.appendFile.Sync(); err != nil {
			last = 0
			flushErr = errors.Join(flushErr, err)
		}
	}
	s.mu.Unlock()
	if last != 0 {
		if err := db.Exec("DELETE FROM task_audit_queue WHERE id <= ?", last).Error; err != nil {
			return err
		}
	}
	return flushErr
}
