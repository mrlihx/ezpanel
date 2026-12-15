package software

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"ezpanel/internal/localize"
	"ezpanel/internal/pathsafe"
	"ezpanel/internal/task"
	"github.com/fsnotify/fsnotify"
)

func (m *Module) rsyncServiceRunning(ctx context.Context) bool {
	state, err := m.packages.Status(ctx, "rsync")
	return err == nil && state.Manageable && state.Running != nil && *state.Running
}

// 每个发送任务维护独立的监听器，配置变动时替换，退出时统一关闭。
func (m *Module) RunRsyncSchedule(ctx context.Context) {
	type worker struct {
		config string
		cancel context.CancelFunc
		done   chan struct{}
	}
	workers := map[string]worker{}
	poll := time.NewTicker(30 * time.Second)
	defer poll.Stop()
	defer func() {
		for _, job := range workers {
			job.cancel()
		}
		for _, job := range workers {
			<-job.done
		}
	}()
	for {
		active := map[string]bool{}
		workspace, err := m.readRsyncWorkspace(ctx)
		if err != nil {
			slog.Error("runtime.reading_rsync_autosync_configuration_failed", "error", err)
		} else {
			hasAutoSender := false
			for _, row := range workspace.Senders {
				if !(row.Schedule == "interval" && row.CheckMinutes == 0) {
					hasAutoSender = true
					break
				}
			}
			if hasAutoSender && m.rsyncServiceRunning(ctx) {
				for _, row := range workspace.Senders {
					if row.Schedule == "interval" && row.CheckMinutes == 0 {
						continue
					}
					active[row.ID] = true
					var rule rsyncRule
					for _, candidate := range workspace.Rules {
						if candidate.ID == row.RuleID {
							rule = candidate
							break
						}
					}
					config, _ := json.Marshal(struct {
						Sender rsyncSender
						Rule   rsyncRule
						Secret string
					}{row, rule, workspace.Secrets[row.ID]})
					job, exists := workers[row.ID]
					if exists && job.config == string(config) {
						continue
					}
					if exists {
						job.cancel()
						<-job.done
					}
					workerCtx, cancel := context.WithCancel(ctx)
					job = worker{config: string(config), cancel: cancel, done: make(chan struct{})}
					workers[row.ID] = job
					go func(row rsyncSender, job worker) {
						defer close(job.done)
						for workerCtx.Err() == nil {
							m.runRsyncWatch(workerCtx, workspace, row)
							select {
							case <-workerCtx.Done():
								return
							case <-time.After(time.Minute):
							}
						}
					}(row, job)
				}
			}
		}
		for id, job := range workers {
			if !active[id] {
				job.cancel()
				<-job.done
				delete(workers, id)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-m.rsyncChanged:
		case <-poll.C:
		}
	}
}

func (m *Module) runRsyncWatch(ctx context.Context, workspace rsyncWorkspace, row rsyncSender) {
	var watcher *fsnotify.Watcher
	var events <-chan fsnotify.Event
	var watchErrors <-chan error
	var rescanAt time.Time
	addTree := func(root string) error {
		return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if entry.IsDir() {
				return watcher.Add(path)
			}
			return nil
		})
	}
	if row.Schedule == "realtime" {
		var err error
		watcher, err = fsnotify.NewBufferedWatcher(256)
		if err != nil {
			slog.Error("runtime.failed_to_create_rsync_live_listening", "task", row.Name, "error", err)
			return
		}
		defer watcher.Close()
		if err = watcher.Add(filepath.Dir(row.Source)); err != nil {
			slog.Error("runtime.failed_to_watch_the_parent_directory_of", "task", row.Name, "error", err)
			return
		}
		if err := addTree(row.Source); err != nil {
			rescanAt = time.Now().Add(time.Minute)
			slog.Error("runtime.failed_to_listen_to_rsync_data_source", "task", row.Name, "error", err)
		}
		events, watchErrors = watcher.Events, watcher.Errors
	}
	var interval <-chan time.Time
	if row.CheckMinutes > 0 {
		timer := time.NewTicker(time.Duration(row.CheckMinutes) * time.Minute)
		defer timer.Stop()
		interval = timer.C
	}
	// 合并连续写入；已有同步占用资源时保留待同步标记。
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	completed := make(chan error, 1)
	dirty := row.Schedule == "realtime"
	trigger := localize.Encode(localize.New("software.rsync.trigger_realtime"))
	var retryAt time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-events:
			if !ok {
				return
			}
			if !pathsafe.Contains(row.Source, event.Name) {
				continue
			}
			dirty, trigger = true, localize.Encode(localize.New("software.rsync.trigger_file_change"))
			if event.Has(fsnotify.Create) {
				if info, err := os.Lstat(event.Name); err == nil && info.IsDir() {
					if err := addTree(event.Name); err != nil {
						rescanAt = time.Now().Add(time.Minute)
						slog.Error("runtime.failed_to_add_the_rsync_subdirectory_watcher", "task", row.Name, "error", err)
					}
				}
			}
		case err, ok := <-watchErrors:
			if !ok {
				return
			}
			dirty = true
			rescanAt = time.Now()
			slog.Error("runtime.rsync_the_directory_is_listening_abnormally", "task", row.Name, "error", err)
		case err := <-completed:
			if err != nil {
				dirty = true
				retryAt = time.Now().Add(time.Minute)
			}
		case <-interval:
			dirty, trigger = true, localize.Encode(localize.New("software.rsync.trigger_interval"))
		case now := <-tick.C:
			if !rescanAt.IsZero() && !now.Before(rescanAt) {
				if err := addTree(row.Source); err != nil {
					rescanAt = now.Add(time.Minute)
					slog.Warn("runtime.failed_to_rehearse_rsync_data_source_directory", "task", row.Name, "error", err)
				} else {
					rescanAt = time.Time{}
					dirty, trigger = true, localize.Encode(localize.New("software.rsync.trigger_rewatch"))
				}
			}
			if !dirty || now.Before(retryAt) {
				continue
			}
			_, err := m.submitRsyncSender(ctx, workspace, row, "system", "", trigger, completed)
			if errors.Is(err, task.ErrBusy) {
				continue
			}
			if err != nil {
				slog.Error("runtime.failed_to_submit_the_automatic_rsync_job", "task", row.Name, "error", err)
				retryAt = now.Add(time.Minute)
				continue
			}
			dirty = false
		}
	}
}
