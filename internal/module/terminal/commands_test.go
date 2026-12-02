package terminal

import (
	"context"
	"encoding/json"
	"testing"

	"ezpanel/internal/store"
)

func TestSeedDefaultCommands(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}

	// First initialization seeds the default install command.
	m := New(context.Background(), db, nil, "")
	defer m.Close()

	var row store.Setting
	if err := db.Where("key = ?", defaultCommandsSettingKey).First(&row).Error; err != nil {
		t.Fatalf("expected seeded commands row, got %v", err)
	}
	var list []savedQuickCommand
	if err := json.Unmarshal([]byte(row.Value), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Name != defaultInstallCommandName || list[0].Command != defaultInstallCommand {
		t.Fatalf("unexpected seeded commands: %+v", list)
	}

	// Calling again does not duplicate.
	seedDefaultCommands(db)
	if err := db.Where("key = ?", defaultCommandsSettingKey).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	list = nil
	if err := json.Unmarshal([]byte(row.Value), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("expected no duplicate commands, got %d", len(list))
	}

	// If user deletes the command later, re-running seedDefaultCommands does not resurrect it.
	if err := db.Save(&store.Setting{Key: defaultCommandsSettingKey, Value: "[]"}).Error; err != nil {
		t.Fatal(err)
	}
	seedDefaultCommands(db)
	if err := db.Where("key = ?", defaultCommandsSettingKey).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	list = nil
	if err := json.Unmarshal([]byte(row.Value), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("expected deleted command not to be re-seeded, got %+v", list)
	}
}
