// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"fmt"
	"time"
)

const externalSpoolFirstID = 254

func virtualSpoolID(id *float64) int {
	if id != nil {
		switch *id {
		case 254, 255:
			return int(*id)
		case 0xfe00, 0xff00:
			return int(*id) >> 8
		}
	}
	return -1
}

// Normalize aliases before merging deltas by ID. An explicit empty array
// clears both slots, while a malformed report leaves the last valid state.
func normalizeVirtualSpoolReport(report map[string]any) {
	value, present := report["vir_slot"]
	if !present {
		return
	}
	delete(report, "vir_slot")
	rows, ok := value.([]any)
	if !ok {
		return
	}
	var slots []any
	for _, row := range rows {
		tray, _ := row.(map[string]any)
		id := virtualSpoolID(numberAt(tray, "id"))
		if id >= externalSpoolFirstID {
			tray["id"] = float64(id)
			slots = append(slots, tray)
		}
	}
	if len(slots) > 0 || len(rows) == 0 {
		report["vir_slot"] = slots
	}
}

func reportedExternalMaterial(tray map[string]any) bool {
	return cleanPrinter(tray["tray_type"]) != "" || cleanPrinter(tray["tray_id_name"]) != "" ||
		cleanPrinter(tray["tray_sub_brands"]) != ""
}

func externalSpoolChanged(old, update map[string]any) bool {
	if material, present := update["tray_type"].(string); present && material == "" && !reportedExternalMaterial(update) {
		return true
	}
	for _, key := range []string{"tray_type", "tray_id_name", "tray_sub_brands", "tray_info_idx"} {
		if previous := cleanPrinter(old[key]); previous != "" {
			if current, present := update[key]; present && cleanPrinter(current) != previous {
				return true
			}
		}
	}
	if previous, current := normalizeRGBA(cleanPrinter(old["tray_color"])), normalizeRGBA(cleanPrinter(update["tray_color"])); previous != "" && current != "" && previous != current {
		return true
	}
	return false
}

func readExternalSpools(raw map[string]any, times map[string]time.Time, now time.Time) []amsSlot {
	selected := -1
	if current := numberAt(raw, "ams.tray_now"); current != nil && *current != 255 && printerFieldFresh(times, "ams.tray_now", now) {
		selected = virtualSpoolID(current)
	}
	var out []amsSlot
	appendTray := func(tray map[string]any, prefix string, id int, label string, active bool) {
		fresh := map[string]any{}
		for _, key := range []string{"tray_type", "tray_id_name", "tray_sub_brands", "tray_info_idx", "tray_color", "cols", "remain", "tray_weight"} {
			if value, present := tray[key]; present && printerFieldFresh(times, prefix+"."+key, now) {
				fresh[key] = value
			}
		}
		// Empty slots can carry a default opaque color. Require a material report.
		if reportedExternalMaterial(fresh) {
			slot := decodeTray(fresh, id)
			slot.Label, slot.Known, slot.Active = label, true, active
			out = append(out, slot)
		}
	}
	if rows, ok := raw["vir_slot"].([]any); ok {
		for id := externalSpoolFirstID; id <= 255; id++ {
			for _, row := range rows {
				tray, _ := row.(map[string]any)
				if virtualSpoolID(numberAt(tray, "id")) == id {
					appendTray(tray, fmt.Sprintf("vir_slot[%d]", id), id, fmt.Sprintf("外置 %d", id-externalSpoolFirstID+1), selected == id)
					break
				}
			}
		}
		return out
	}
	if tray, ok := raw["vt_tray"].(map[string]any); ok {
		appendTray(tray, "vt_tray", externalSpoolFirstID, "外置", selected >= externalSpoolFirstID)
	}
	return out
}
