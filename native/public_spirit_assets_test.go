// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"bytes"
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func publicSpiritSource(t *testing.T, audio bool) (string, spiritAssets) {
	t.Helper()
	root := t.TempDir()
	writeSpiritTestPNG(t, filepath.Join(root, "assets", "maker.png"), image.NewGray(image.Rect(0, 0, 4, 4)))
	a := spiritAssets{Version: 1, Roles: []spiritRole{{ID: "demo", Name: "示例监工", Portrait: "assets/maker.png"}}}
	if audio {
		wav, err := os.ReadFile(testWAV(t, 1, 24000, 1))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(root, "assets", "voice.wav"), wav, 0600); err != nil {
			t.Fatal(err)
		}
		a.Roles[0].Scenes = map[string]map[string][]string{"universal": {"printing": {"assets/maker.png"}}}
		a.Roles[0].Voices = map[string]string{"printing": "assets/voice.wav"}
	}
	return root, a
}

func writePublicSpiritIndex(t *testing.T, root string, a spiritAssets, bom bool) string {
	t.Helper()
	b, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	if bom {
		b = append([]byte{0xef, 0xbb, 0xbf}, b...)
	}
	path := filepath.Join(root, "source-index.json")
	if err = os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPublicSpiritBuilderAcceptsRelativeCustomRoleAndPreservesSources(t *testing.T) {
	root, a := publicSpiritSource(t, true)
	a.Roles[0].ID = "my-maker_2"
	index := writePublicSpiritIndex(t, root, a, false)
	before := map[string][]byte{}
	for _, name := range []string{"assets/maker.png", "assets/voice.wav", "source-index.json"} {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		before[name] = data
	}
	out := filepath.Join(t.TempDir(), "new-pack")
	if err := buildSpiritAssets([]string{"--source", index, "--out", out}); err != nil {
		t.Fatal(err)
	}
	pack, err := loadSpiritAssets(out)
	if err != nil || len(pack.Roles) != 1 || pack.Roles[0].ID != "my-maker_2" {
		t.Fatalf("custom pack=%+v err=%v", pack, err)
	}
	prefs := defaultSpiritPreferences(pack)
	if prefs.Role != "my-maker_2" || prefs.Sound {
		t.Fatalf("first role and silent default not retained: %+v", prefs)
	}
	voice, err := spiritAssetPath(out, pack.Roles[0].Voices["printing"])
	if err != nil || validateSpiritWAV(voice) != nil {
		t.Fatalf("optional voice was not copied as a valid WAV: %v", err)
	}
	if copied, err := os.ReadFile(voice); err != nil || !bytes.Equal(copied, before["assets/voice.wav"]) {
		t.Fatal("voice import altered the source sentence")
	}
	manifest, err := os.ReadFile(filepath.Join(out, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	encodedRoot, _ := json.Marshal(root)
	if bytes.Contains(manifest, encodedRoot[1:len(encodedRoot)-1]) {
		t.Fatal("installed manifest leaked the original source directory")
	}
	for _, path := range []string{pack.Roles[0].Portrait, pack.Roles[0].Scenes["universal"]["printing"][0], pack.Roles[0].Voices["printing"]} {
		if filepath.IsAbs(path) || strings.Contains(path, "\\") {
			t.Fatalf("nonportable installed reference: %q", path)
		}
	}
	for name, wanted := range before {
		after, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil || !bytes.Equal(after, wanted) {
			t.Fatalf("source changed: %s (%v)", name, err)
		}
	}
}

func TestPublicSpiritPortraitOnlyPackAndWindowsBOM(t *testing.T) {
	root, a := publicSpiritSource(t, false)
	index := writePublicSpiritIndex(t, root, a, true)
	out := filepath.Join(t.TempDir(), "portrait-only")
	if err := buildSpiritAssets([]string{"--source", index, "--out", out}); err != nil {
		t.Fatal(err)
	}
	pack, err := loadSpiritAssets(out)
	if err != nil {
		t.Fatal(err)
	}
	ui := newSpiritUI(pack, filepath.Join(t.TempDir(), "preferences.json"), false)
	path, err := ui.artwork(printerView{State: "RUNNING"}, exampleConfig(), time.Now())
	if err != nil || !strings.HasSuffix(path, "portrait.png") {
		t.Fatalf("portrait-only fallback=%q %v", path, err)
	}
	if len(ui.plan(exampleConfig(), &weatherStore{}, time.Now(), printerView{Stale: true})) == 0 {
		t.Fatal("portrait-only package did not produce a screen")
	}
}

func TestPublicSpiritArtworkUsesUniversalCurrentAction(t *testing.T) {
	root, catalog := newSpiritTestPack(t)
	catalog.Roles = catalog.Roles[:1]
	catalog.Root = root
	writeSpiritTestPNG(t, filepath.Join(root, "images", "action.png"), image.NewGray(image.Rect(0, 0, 2, 2)))
	catalog.Roles[0].Scenes["universal"]["printing"] = []string{"images/action.png"}
	ui := newSpiritUI(&catalog, filepath.Join(t.TempDir(), "preferences.json"), false)
	c := exampleConfig()
	c.PrinterModel = "X2D"
	got, err := ui.artwork(printerView{State: "RUNNING"}, c, time.Now())
	if err != nil || got != filepath.Join(root, "images", "action.png") {
		t.Fatalf("universal printing action was ignored: %q %v", got, err)
	}
}

func TestPublicSpiritBuilderNeverOverwritesPackOrVoiceDirectory(t *testing.T) {
	root, a := publicSpiritSource(t, false)
	index := writePublicSpiritIndex(t, root, a, false)
	out := filepath.Join(t.TempDir(), "existing")
	if err := os.MkdirAll(filepath.Join(out, "voices"), 0700); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(out, "voices", "keep.txt")
	if err := os.WriteFile(sentinel, []byte("accepted voice assets"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := buildSpiritAssets([]string{"--source", index, "--out", out}); err == nil {
		t.Fatal("existing voice directory accepted for replacement")
	}
	if data, err := os.ReadFile(sentinel); err != nil || string(data) != "accepted voice assets" {
		t.Fatal("existing voice asset changed")
	}
	out = filepath.Join(t.TempDir(), "built")
	if err := buildSpiritAssets([]string{"--source", index, "--out", out}); err != nil {
		t.Fatal(err)
	}
	if err := buildSpiritAssets([]string{"--source", index, "--out", out}); err == nil {
		t.Fatal("existing installed pack accepted for replacement")
	}
}

func TestPublicSpiritMissingPackDryRunFallsBackWithoutChangingConfig(t *testing.T) {
	base := t.TempDir()
	config := filepath.Join(base, "config.json")
	data, _ := json.Marshal(exampleConfig())
	data = append([]byte{0xef, 0xbb, 0xbf}, data...)
	if err := os.WriteFile(config, data, 0600); err != nil {
		t.Fatal(err)
	}
	out, err := os.CreateTemp(t.TempDir(), "plan-")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	oldStdout := os.Stdout
	os.Stdout = out
	defer func() { os.Stdout = oldStdout }()
	err = screen([]string{"--config", config, "--base", base, "--spirits", filepath.Join(base, "missing"), "--dry-run"})
	os.Stdout = oldStdout
	if err != nil {
		t.Fatal(err)
	}
	if _, err = out.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	var runs []textRun
	if err = json.NewDecoder(out).Decode(&runs); err != nil {
		t.Fatal(err)
	}
	foundAMS := false
	for _, run := range runs {
		foundAMS = foundAMS || strings.Contains(run.Text, "AMS")
		if run.Kind == "image" {
			t.Fatal("missing pack still attempted to render artwork")
		}
	}
	if !foundAMS {
		t.Fatal("missing pack did not fall back to the basic AMS screen")
	}
	if after, err := os.ReadFile(config); err != nil || !bytes.Equal(after, data) {
		t.Fatal("fallback changed the user's configuration")
	}
}

func TestPublicSpiritRelativePackRootAndForeignDriveReferences(t *testing.T) {
	root, _ := newSpiritTestPack(t)
	before, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(filepath.Dir(root)); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(before)
	pack, err := loadSpiritAssets(filepath.Base(root))
	if err != nil || len(pack.Roles) != 2 {
		t.Fatalf("relative character root was rejected: %v", err)
	}
	for _, reference := range []string{"C:/outside.png", "assets/a.png:secret", "file:///outside.png"} {
		if _, err := spiritAssetPath(root, reference); err == nil {
			t.Fatalf("nonportable drive/stream reference accepted: %s", reference)
		}
	}
}
