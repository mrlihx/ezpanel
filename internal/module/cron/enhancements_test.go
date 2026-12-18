package cron

import (
	"context"
	"errors"
	"ezpanel/internal/config"
	"ezpanel/internal/store"
	"ezpanel/internal/task"
	"path/filepath"
	"testing"
	"time"
)

type mockAlertSender struct {
	calls int
	title string
	body  string
}

func (s *mockAlertSender) SendAlert(_ context.Context, _ []string, title, message string) error {
	s.calls++
	s.title = title
	s.body = message
	return nil
}

func TestSelectGFSToDelete(t *testing.T) {
	loc := time.UTC
	// 2026-06-15 is Monday (ISO Week 25), 2026-06-14 is Sunday (ISO Week 24).
	base := time.Date(2026, 6, 15, 12, 0, 0, 0, loc)
	times := []time.Time{
		base,                                     // 0: Jun 15 (day1, W25, Jun) -> keep
		base.Add(-6 * time.Hour),                 // 1: Jun 15 06:00 (dup day1) -> delete
		base.AddDate(0, 0, -1),                   // 2: Jun 14 (day2, W24, Jun) -> keep
		base.AddDate(0, 0, -2),                   // 3: Jun 13 (day3, W24, Jun) -> delete
		base.AddDate(0, 0, -3),                   // 4: Jun 12 (day4, W24, Jun) -> delete
		time.Date(2026, 5, 20, 12, 0, 0, 0, loc), // 5: May 20 (May -> monthly 2) -> keep
		time.Date(2026, 5, 19, 12, 0, 0, 0, loc), // 6: May 19 (dup May) -> delete
	}

	del := selectGFSToDelete(times, 2, 2, 2, loc)
	want := []int{1, 3, 4, 6}
	if len(del) != len(want) {
		t.Fatalf("expected delete indices %v, got %v", want, del)
	}
	for i := range want {
		if del[i] != want[i] {
			t.Fatalf("expected delete indices %v, got %v", want, del)
		}
	}
}

func TestRetryAndAlertOnFailure(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	cfg := config.Config{InstallDir: dir, Timezone: "UTC"}
	tasks, err := task.New(t.Context(), db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tasks.Close)

	attempts := 0
	sender := &mockAlertSender{}
	m := &Module{
		db:       db,
		cfg:      cfg,
		tasks:    tasks,
		location: time.UTC,
		restartProject: func(_ context.Context, _ string, _ func(string)) error {
			attempts++
			return errors.New("boom")
		},
		retryBackoff: func(int) time.Duration { return time.Millisecond },
	}
	m.SetAlertSender(sender)

	job := store.CronJob{ID: "job-1", Name: "Restart Demo", Type: "restart_project"}
	jcfg := jobConfig{TargetID: "p1", TargetName: "demo", RetryCount: 2, AlertOnFailure: true}

	done := make(chan error, 1)
	_, err = tasks.Submit(task.Meta{Module: "cron", Action: "restart_project", Target: "demo", Username: "admin"}, func(ctx context.Context, log *task.Log) (any, error) {
		res, execErr := m.executeWithRetryAndAlert(ctx, job, jcfg, log)
		done <- execErr
		return res, execErr
	})
	if err != nil {
		t.Fatal(err)
	}
	execErr := <-done
	if execErr == nil {
		t.Fatal("expected error, got nil")
	}
	if attempts != 3 {
		t.Fatalf("expected 3 total attempts (1 + 2 retries), got %d", attempts)
	}
	if sender.calls != 1 {
		t.Fatalf("expected 1 alert call, got %d", sender.calls)
	}
}
