// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func TestCatalogColorsUseOfficialMaterialAndRGBA(t *testing.T) {
	cases := []struct{ id, rgba, want, series string }{{"GFA18", "FFB549FF", "橙黄色", "PLA Lite"}, {"GFA08", "2D2B28FF", "黑色", "PLA Sparkle"}, {"GFA00", "E4BD68FF", "金色", "PLA Basic"}, {"GFA00", "6F5034FF", "可可棕", "PLA Basic"}, {"GFA01", "CBC6B8FF", "骨白", "PLA Matte"}, {"GFA01", "0078BFFF", "海蓝", "PLA Matte"}, {"GFA00", "000000FF", "黑色", "PLA Basic"}, {"GFA00", "FFFFFFFF", "玉石白", "PLA Basic"}}
	for _, v := range cases {
		s := &printerStore{}
		report := map[string]any{"print": map[string]any{"ams": map[string]any{"ams": []any{map[string]any{"id": "0", "tray": []any{map[string]any{"id": "0", "tray_info_idx": v.id, "tray_color": v.rgba, "cols": []string{v.rgba}, "tray_type": "PLA"}}}}}}}
		b, _ := json.Marshal(report)
		s.ingest(b)
		slot := s.view(time.Now()).AMS[0].Slots[0]
		if slot.ColorName != v.want || slot.Material != v.series {
			t.Fatalf("%s/%s got %s %s, want %s %s", v.id, v.rgba, slot.Material, slot.ColorName, v.series, v.want)
		}
	}
}
func TestSyntheticAMSReplay(t *testing.T) {
	path := "../tests/ams-synthetic.json"
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	s := &printerStore{connected: true, configured: true}
	if !s.ingest(b) {
		t.Fatal("invalid replay")
	}
	view := s.view(time.Now())
	if len(view.AMS) != 2 {
		t.Fatal("expected two synthetic units")
	}
	occupied := 0
	for _, u := range view.AMS {
		for _, sl := range u.Slots {
			if !sl.Occupied {
				continue
			}
			occupied++
			if sl.ColorName == "彩" || sl.ColorName == "" || strings.HasPrefix(sl.ColorName, "#") {
				t.Fatalf("synthetic color not resolved: %s", sl.Label)
			}
		}
	}
	if occupied != 2 {
		t.Fatal("expected two populated synthetic slots")
	}
}

func TestOfficialColorsRequireMatchingSeriesAndCompleteColor(t *testing.T) {
	a, _, _ := filamentColor("GFA00", "FFFFFFFF", nil)
	b, _, _ := filamentColor("GFA01", "FFFFFFFF", nil)
	if a != "玉石白" || b != "象牙白" {
		t.Fatal(a, b)
	}
	for _, v := range []struct {
		id, rgba string
		cols     []any
	}{{"UNKNOWN", "E4BD68FF", nil}, {"GFA00", "E4BD68FF", []any{"FFFFFFFF"}}} {
		name, _, source := filamentColor(v.id, v.rgba, v.cols)
		if source != "hex" || name != "#E4BD68" {
			t.Fatal(name, source)
		}
	}
	if name, _, source := filamentColor("GFA00", "E4BD68FF", []any{"E4BD68FF", "FFFFFFFF"}); source != "multicolor" || name != "多色" {
		t.Fatal(name, source)
	}
}
