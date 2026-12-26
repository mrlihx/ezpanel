package backup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	"ezpanel/internal/store"
	"gorm.io/gorm"
)

const backupTransferPrefix = "backup.remote-pending."

type multipartJournalKey struct{}

type backupTransfer struct {
	Kind, ID, StorageID, Key, FilePath, UploadID, Location string
	Size                                                   int64
	KeepLocal, Confirmed                                   bool
	CreatedAt                                              time.Time
}

var errChannelPendingBackup = errors.New("该渠道有待登记的远端备份，请先处理备份恢复记录")

func (row backupChannel) backupLocation() string {
	metadata := ""
	switch {
	case row.Protocol == "s3":
		meta := parseS3Metadata(row.Fingerprint)
		metadata = fmt.Sprintf("%s\x00%s\x00%s\x00%t", meta.Bucket, meta.Prefix, meta.Region, meta.PathStyle)
	case row.Protocol == "gdrive":
		meta := parseGDriveMetadata(row.Fingerprint)
		metadata = fmt.Sprintf("%s\x00%s", meta.FolderID, meta.Prefix)
	case strings.HasPrefix(row.Protocol, PluginProtocolPrefix):
		metadata = row.Secret
	}
	sum := sha256.Sum256([]byte(strings.Join([]string{row.Protocol, row.Endpoint, row.Username, metadata}, "\x00")))
	return fmt.Sprintf("%x", sum)
}

func checkPendingBackupChannel(tx *gorm.DB, id string) error {
	var count int64
	err := tx.Model(&store.Setting{}).Where("key LIKE ? AND json_extract(value, '$.StorageID') = ?", backupTransferPrefix+"%", id).Count(&count).Error
	if err == nil && count > 0 {
		err = errChannelPendingBackup
	}
	return err
}

func (m *Module) checkBackupTransferLocation(ctx context.Context, t backupTransfer) (string, error) {
	var row backupChannel
	if err := m.db.WithContext(ctx).First(&row, "id = ?", t.StorageID).Error; err != nil {
		return "", fmt.Errorf("无法核对远端备份 %s 的原渠道: %w", t.ID, err)
	}
	location := row.backupLocation()
	if t.Location != "" && t.Location != location {
		return "", fmt.Errorf("远端备份 %s 的渠道位置已变化，请恢复原渠道后重试", t.ID)
	}
	return location, nil
}

func (t backupTransfer) settingKey() string {
	return backupTransferPrefix + t.Kind + "." + t.ID
}

func (m *Module) saveBackupTransfer(ctx context.Context, t backupTransfer) error {
	raw, err := json.Marshal(t)
	if err != nil {
		return err
	}
	return m.db.WithContext(ctx).Save(&store.Setting{Key: t.settingKey(), Value: string(raw)}).Error
}

func (m *Module) commitBackupTransfer(ctx context.Context, t backupTransfer) error {
	if t.Location == "" {
		return errors.New("缺少远端备份位置，需先核对远端归档")
	}
	if _, err := m.checkBackupTransferLocation(ctx, t); err != nil {
		return err
	}
	table := "site_backups"
	if t.Kind == "database" {
		table = "db_backups"
	}
	fields := map[string]any{"storage_type": "remote", "storage_id": t.StorageID, "remote_key": t.Key}
	if !t.KeepLocal {
		fields["file_path"] = ""
	}
	result := m.db.WithContext(ctx).Table(table).Where("id = ?", t.ID).Updates(fields)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	if !t.KeepLocal {
		if err := os.Remove(t.FilePath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return m.db.WithContext(ctx).Delete(&store.Setting{}, "key = ?", t.settingKey()).Error
}

func (m *Module) RunTransferRecovery(ctx context.Context) {
	tick := time.NewTicker(15 * time.Minute)
	defer tick.Stop()
	for {
		if err := m.recoverBackupTransfers(ctx, time.Now()); err != nil {
			slog.Warn("backup transfer recovery", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (m *Module) recoverBackupTransfers(ctx context.Context, now time.Time) error {
	var settings []store.Setting
	if err := m.db.WithContext(ctx).Where("key LIKE ?", backupTransferPrefix+"%").Find(&settings).Error; err != nil {
		return err
	}
	var errs []error
	for _, setting := range settings {
		var pending backupTransfer
		if err := json.Unmarshal([]byte(setting.Value), &pending); err != nil {
			errs = append(errs, err)
			continue
		}
		// 备份通道的上传超时是 30 分钟，给仍在运行的任务留出完成窗口。
		if now.Sub(pending.CreatedAt) < 40*time.Minute {
			continue
		}
		if err := m.recoverBackupTransfer(ctx, pending, now); err != nil {
			slog.Warn("backup registration pending", "backup", pending.ID, "channel", pending.StorageID, "error", err)
		}
	}
	return errors.Join(errs...)
}

func (m *Module) recoverBackupTransfer(ctx context.Context, t backupTransfer, now time.Time) error {
	location, err := m.checkBackupTransferLocation(ctx, t)
	if err != nil {
		return err
	}
	if t.Confirmed && t.Location != "" {
		return m.commitBackupTransfer(ctx, t)
	}
	// 合并响应未知时核对归档内容，避免同名对象被误登记为本次备份。
	match, err := m.matchesRemoteBackup(ctx, t)
	if err == nil && match {
		t.Confirmed, t.Location = true, location
		if err := m.saveBackupTransfer(ctx, t); err != nil {
			return err
		}
		return m.commitBackupTransfer(ctx, t)
	}
	if t.Location == "" {
		return fmt.Errorf("旧版远端备份 %s 的位置无法确认，请核对原渠道和本地归档", t.ID)
	}
	if !errors.Is(err, os.ErrNotExist) && err != nil {
		return err
	}
	if now.Sub(t.CreatedAt) < 24*time.Hour {
		return nil
	}
	if t.UploadID != "" {
		target, err := m.channels.target(ctx, t.StorageID, false)
		if err != nil {
			return err
		}
		abortCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		if err := target.s3AbortMultipart(abortCtx, s3ObjectKey(target.s3Config().Prefix, t.Key), t.UploadID); err != nil {
			return err
		}
	}
	return m.db.WithContext(ctx).Delete(&store.Setting{}, "key = ?", t.settingKey()).Error
}

func (m *Module) matchesRemoteBackup(ctx context.Context, t backupTransfer) (bool, error) {
	local, err := os.Open(t.FilePath)
	if err != nil {
		return false, err
	}
	defer local.Close()
	remote, err := m.remote.Open(ctx, t.StorageID, t.Key)
	if err != nil {
		return false, err
	}
	defer remote.Close()
	have, want := sha256.New(), sha256.New()
	n, err := io.Copy(have, io.LimitReader(remote, t.Size+1))
	if err != nil || n != t.Size {
		return false, err
	}
	n, err = io.Copy(want, io.LimitReader(local, t.Size+1))
	return err == nil && n == t.Size && bytes.Equal(have.Sum(nil), want.Sum(nil)), err
}
