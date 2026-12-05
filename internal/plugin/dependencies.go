package plugin

import (
	"encoding/json"
	"fmt"

	"ezpanel/internal/localize"
	"ezpanel/internal/store"
)

func (m *Module) checkDependencies(manifest Manifest, running bool) error {
	stack := map[string]bool{manifest.ID: true}
	checked := map[string]bool{}
	var visit func(Manifest) error
	visit = func(current Manifest) error {
		for id, minimum := range current.Dependencies {
			if stack[id] {
				return localize.Error("error.circulation_dependency_found", fmt.Sprintf("%s", id))
			}
			var row store.Plugin
			if err := m.db.First(&row, "id = ?", id).Error; err != nil {
				return localize.Error("error.please_install_a_dependency_plugin_first_at", fmt.Sprintf("%s", id), fmt.Sprintf("%s", minimum))
			}
			if cmp, err := CompareVersion(row.Version, minimum); err != nil || cmp < 0 {
				return localize.Error("error.reliance_plugins_at_least_we_need_a", fmt.Sprintf("%s", id), fmt.Sprintf("%s", minimum))
			}
			if running && (!row.Enabled || m.status(row) != "running") {
				return localize.Error("error.please_start_the_dependent_plugin_first", fmt.Sprintf("%s", id))
			}
			if !checked[id] {
				var next Manifest
				if err := json.Unmarshal([]byte(row.Manifest), &next); err != nil {
					return localize.Error("error.could_not_read_the_manifest_for_dependency", fmt.Sprintf("%s", id))
				}
				stack[id] = true
				if err := visit(next); err != nil {
					return err
				}
				delete(stack, id)
				checked[id] = true
			}
		}
		return nil
	}
	return visit(manifest)
}

func (m *Module) checkDependents(id, version string) error {
	var rows []store.Plugin
	if err := m.db.Select("id, manifest").Where("enabled = ? AND id <> ?", true, id).Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		var mf Manifest
		if err := json.Unmarshal([]byte(row.Manifest), &mf); err != nil {
			return err
		}
		if minimum, ok := mf.Dependencies[id]; ok {
			cmp, _ := CompareVersion(version, minimum)
			if version == "" || cmp < 0 {
				return localize.Error("error.plugin_dependency_at_least_disable_it_please", fmt.Sprintf("%s", row.ID), fmt.Sprintf("%s", id), fmt.Sprintf("%s", minimum), fmt.Sprintf("%s", row.ID))
			}
		}
	}
	return nil
}
