// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSpiritPreferencesRoundTripAndReplaceExistingFile(t *testing.T) {
	a := spiritTestCatalog()
	path := filepath.Join(t.TempDir(), "nested", "preferences.json")
	p := defaultSpiritPreferences(&a)
	if !validSpiritPreferences(p, &a) {
		t.Fatal("default preferences are not valid for the available roles")
	}
	if err := saveSpiritPreferences(path, p, &a); err != nil {
		t.Fatal(err)
	}
	p.Role, p.Art, p.Motion, p.Sound, p.Volume = "fish", "portrait", false, true, 100
	if err := saveSpiritPreferences(path, p, &a); err != nil {
		t.Fatalf("replace existing preferences: %v", err)
	}
	got, ok := loadSpiritPreferences(path, &a)
	if !ok || got != p {
		t.Fatalf("round trip got=%+v loaded=%v want=%+v", got, ok, p)
	}
	matches, err := filepath.Glob(filepath.Join(filepath.Dir(path), ".preferences-*"))
	if err != nil || len(matches) != 0 {
		t.Fatalf("temporary save files remain: %v, %v", matches, err)
	}
}

func TestSpiritPreferencesValidateRoleArtVersionAndVolume(t *testing.T) {
	a := spiritTestCatalog()
	for _, volume := range []int{0, 100} {
		p := defaultSpiritPreferences(&a)
		p.Volume = volume
		if !validSpiritPreferences(p, &a) {
			t.Fatalf("valid volume boundary %d rejected", volume)
		}
	}
	for _, tc := range []struct {
		name string
		edit func(*spiritPreferences)
	}{
		{"unknown-role", func(p *spiritPreferences) { p.Role = "other" }},
		{"unavailable-role", func(p *spiritPreferences) { p.Role = "furina" }},
		{"empty-role", func(p *spiritPreferences) { p.Role = "" }},
		{"negative-volume", func(p *spiritPreferences) { p.Volume = -1 }},
		{"over-volume", func(p *spiritPreferences) { p.Volume = 101 }},
		{"unknown-art", func(p *spiritPreferences) { p.Art = "stretch" }},
		{"unsupported-version", func(p *spiritPreferences) { p.Version = 2 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := defaultSpiritPreferences(&a)
			tc.edit(&p)
			if validSpiritPreferences(p, &a) {
				t.Fatal("invalid settings accepted")
			}
		})
	}
}

func TestSpiritPreferencesInvalidSavePreservesExistingBytes(t *testing.T) {
	a := spiritTestCatalog()
	path := filepath.Join(t.TempDir(), "preferences.json")
	p := defaultSpiritPreferences(&a)
	if err := saveSpiritPreferences(path, p, &a); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	p.Volume = -1
	if err := saveSpiritPreferences(path, p, &a); err == nil {
		t.Fatal("invalid save succeeded")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("invalid save changed old preferences: %v", err)
	}
}

func TestSpiritPreferencesBadLoadLeavesFileUntouched(t *testing.T) {
	a := spiritTestCatalog()
	valid, err := json.Marshal(defaultSpiritPreferences(&a))
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range [][]byte{
		[]byte("{"), []byte("null"), []byte("[]"), []byte("{}"),
		[]byte(`{"role":"fish","art":"scene","volume":50}`),
		[]byte(`{"version":1,"role":"unknown","art":"scene","volume":50}`),
		[]byte(`{"version":1,"role":"fish","art":"scene","volume":101}`),
		[]byte(`{"version":1,"role":"fish","art":"scene","volume":"loud"}`),
		append(append([]byte(nil), valid...), []byte("{}")...),
		[]byte(strings.Repeat(" ", 8193)),
	} {
		t.Run(string(data[:min(len(data), 80)]), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "preferences.json")
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			got, loaded := loadSpiritPreferences(path, &a)
			if loaded || got != defaultSpiritPreferences(&a) {
				t.Fatalf("bad file accepted or unexpected fallback: %+v, loaded=%v", got, loaded)
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(data, after) {
				t.Fatalf("loading invalid config rewrote it: %v", err)
			}
		})
	}
	missing := filepath.Join(t.TempDir(), "missing.json")
	if _, loaded := loadSpiritPreferences(missing, &a); loaded {
		t.Fatal("missing preferences claimed as loaded")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatal("loading missing preferences created a file")
	}
}

func TestSpiritPreferenceRenameFailureCleansTemporaryFile(t *testing.T) {
	a := spiritTestCatalog()
	parent := t.TempDir()
	blocked := filepath.Join(parent, "preferences.json")
	if err := os.Mkdir(blocked, 0700); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(blocked, "keep")
	if err := os.WriteFile(sentinel, []byte("preserve this"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := saveSpiritPreferences(blocked, defaultSpiritPreferences(&a), &a); err == nil {
		t.Fatal("rename onto nonempty directory succeeded")
	}
	if data, err := os.ReadFile(sentinel); err != nil || string(data) != "preserve this" {
		t.Fatalf("failed save damaged target: %q, %v", data, err)
	}
	matches, err := filepath.Glob(filepath.Join(parent, ".preferences-*"))
	if err != nil || len(matches) != 0 {
		t.Fatalf("failed save leaked temporary files: %v, %v", matches, err)
	}
}
