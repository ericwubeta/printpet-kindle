// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	_ "embed"
	"encoding/json"
	"strconv"
	"strings"
)

// Exact single-color names from BambuStudio's official filament catalog.
// See ../third_party/bambustudio/README.md for source, checksum and attribution.
//
//go:embed bambu_colors.json
var bambuColorData []byte

type officialFilamentColor struct {
	ID       string `json:"id"`
	RGBA     string `json:"rgba"`
	Name     string `json:"zh"`
	Material string `json:"material"`
}

var officialColors = func() map[string]officialFilamentColor {
	var rows []officialFilamentColor
	if json.Unmarshal(bambuColorData, &rows) != nil {
		panic("invalid embedded color catalog")
	}
	out := map[string]officialFilamentColor{}
	for _, r := range rows {
		key := r.ID + "|" + r.RGBA
		if prev, ok := out[key]; ok && prev.Name != r.Name {
			r.Name = ""
		}
		out[key] = r
	}
	return out
}()

func normalizeRGBA(s string) string {
	s = strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(s), "#"))
	if len(s) == 6 {
		s += "FF"
	}
	if len(s) != 8 {
		return ""
	}
	if _, e := strconv.ParseUint(s, 16, 32); e != nil {
		return ""
	}
	return s
}
func filamentColor(id, rgba string, cols []any) (string, string, string) {
	rgba = normalizeRGBA(rgba)
	if rgba == "" || rgba[6:] == "00" {
		return "", "", "unknown"
	}
	if len(cols) > 1 {
		return "多色", "", "multicolor"
	}
	if len(cols) == 1 {
		c, _ := cols[0].(string)
		if normalizeRGBA(c) != rgba {
			return "#" + rgba[:6], "", "hex"
		}
	}
	if r, ok := officialColors[id+"|"+rgba]; ok && r.Name != "" {
		return r.Name, r.Material, "official"
	}
	return "#" + rgba[:6], "", "hex"
}
