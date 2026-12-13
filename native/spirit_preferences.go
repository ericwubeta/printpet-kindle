// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

type spiritPreferences struct {
	Version     int    `json:"version"`
	Role        string `json:"role"`
	Art         string `json:"art"`
	Motion      bool   `json:"motion"`
	Sound       bool   `json:"sound"`
	Volume      int    `json:"volume"`
	Orientation string `json:"orientation,omitempty"`
}

func defaultSpiritPreferences(a *spiritAssets) spiritPreferences {
	return spiritPreferences{Version: 1, Role: a.Roles[0].ID, Art: "scene", Motion: true, Sound: false, Volume: 35, Orientation: orientationPortrait}
}
func validSpiritPreferences(p spiritPreferences, a *spiritAssets) bool {
	return p.Version == 1 && a.role(p.Role).ID == p.Role && (p.Art == "scene" || p.Art == "portrait") && p.Volume >= 0 && p.Volume <= 100 && validOrientation(p.Orientation)
}
func loadSpiritPreferences(path string, a *spiritAssets) (spiritPreferences, bool) {
	var p spiritPreferences
	if err := readLimitedJSON(path, &p, 8192); err != nil || !validSpiritPreferences(p, a) {
		return defaultSpiritPreferences(a), false
	}
	p.Orientation = normalizeOrientation(p.Orientation)
	return p, true
}
func saveSpiritPreferences(path string, p spiritPreferences, a *spiritAssets) error {
	p.Orientation = normalizeOrientation(p.Orientation)
	if !validSpiritPreferences(p, a) {
		return errors.New("invalid character preferences")
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".preferences-*")
	if err != nil {
		return err
	}
	temp := f.Name()
	defer os.Remove(temp)
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(append(b, '\n'))
	}
	if err == nil {
		err = f.Sync()
	}
	ce := f.Close()
	if err != nil {
		return err
	}
	if ce != nil {
		return ce
	}
	return os.Rename(temp, path)
}
