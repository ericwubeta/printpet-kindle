// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"testing"
	"time"
)

func TestExternalSpoolsLegacyDeltaDoesNotCarryWeightAcrossSpoolChanges(t *testing.T) {
	s := &printerStore{connected: true, configured: true}
	s.ingest([]byte(`{"print":{"gcode_state":"RUNNING","ams":{"tray_now":"254"},"vt_tray":{"tray_type":"PLA","tray_color":"FFFFFFFF","remain":"20","tray_weight":"1000"}}}`))
	s.ingest([]byte(`{"print":{"vt_tray":{"remain":"0"}}}`))
	rows := s.view(time.Now()).External
	if len(rows) != 1 || rows[0].Grams == nil || *rows[0].Grams != 0 || rows[0].Material != "PLA" || !rows[0].Active {
		t.Fatalf("valid zero/delta or external activity was lost: %+v", rows)
	}
	s.ingest([]byte(`{"print":{"vt_tray":{"tray_type":"PETG"}}}`))
	rows = s.view(time.Now()).External
	if len(rows) != 1 || rows[0].Material != "PETG" || rows[0].Percent != nil || rows[0].Grams != nil || rows[0].Color != "" {
		t.Fatalf("replacement inherited data from old spool: %+v", rows)
	}
	s.ingest([]byte(`{"print":{"vt_tray":{"tray_type":"","tray_color":"000000FF"}}}`))
	if rows = s.view(time.Now()).External; len(rows) != 0 {
		t.Fatalf("an empty spool with a placeholder color looked occupied: %+v", rows)
	}
}

func TestExternalSpoolsNormalizeVirtualIDsAndIgnoreStaleFields(t *testing.T) {
	s := &printerStore{connected: true, configured: true}
	s.ingest([]byte(`{"print":{"gcode_state":"RUNNING","ams":{"tray_now":"65280"},"vir_slot":[{"id":254,"tray_type":"PETG","remain":40,"tray_weight":1000},{"id":"255","tray_type":"PLA"}],"vt_tray":{"tray_type":"ABS"}}}`))
	s.ingest([]byte(`{"print":{"vir_slot":[{"id":"65024","remain":30}]}}`))
	rows := s.view(time.Now()).External
	if len(rows) != 2 || rows[0].Grams == nil || *rows[0].Grams != 300 || rows[0].Active || !rows[1].Active || rows[1].Material != "PLA" {
		t.Fatalf("virtual slot alias, delta or selected spool is wrong: %+v", rows)
	}
	s.ingest([]byte(`{"print":{"ams":{"tray_now":"255"}}}`))
	s.fieldTimes["vir_slot[254].tray_weight"] = time.Now().Add(-91 * time.Second)
	rows = s.view(time.Now()).External
	if len(rows) != 2 || rows[0].Grams != nil || rows[0].Percent == nil || rows[0].Active || rows[1].Active {
		t.Fatalf("stale weight or the no-current-tray code was trusted: %+v", rows)
	}
	s.ingest([]byte(`{"print":{"vir_slot":[]}}`))
	if rows = s.view(time.Now()).External; len(rows) != 0 {
		t.Fatalf("cleared virtual slots fell back to old data: %+v", rows)
	}
}
