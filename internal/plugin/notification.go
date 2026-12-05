package plugin

import (
	"context"
	"time"

	"ezpanel/internal/localize"
	"ezpanel/internal/module/alerts"
)

const notificationCallback = "_panel/notification"

func (m *Module) NotificationProviderReady(id string) bool {
	_, manifest, err := m.readyPlugin(id)
	return err == nil && manifest.NotificationProvider != nil && m.checkPermission(id, manifest, "notifications.provider") == nil
}

func (m *Module) SendProviderNotification(ctx context.Context, id string, notice alerts.ProviderNotice) error {
	run, manifest, err := m.readyPlugin(id)
	if err != nil || manifest.NotificationProvider == nil {
		return localize.Error("error.notifier_channel_plugin_not_running")
	}
	if err := m.checkPermission(id, manifest, "notifications.provider"); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	_, err = invokePlugin(ctx, run, id, notificationCallback, notice)
	return err
}
