// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeSpiritTestPNG(t *testing.T, path string, img image.Image) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func spiritTestCatalog() spiritAssets {
	return spiritAssets{Version: 1, Roles: []spiritRole{
		{ID: "fish", Name: "大肥鱼", Portrait: "images/fish.png", Scenes: map[string]map[string][]string{"universal": {"printing": {"images/fish.png"}}}, Voices: map[string]string{"printing": "voices/fish.wav"}},
		{ID: "hutao", Name: "胡桃", Portrait: "images/hutao.png", Scenes: map[string]map[string][]string{"enclosed": {"paused": {"images/hutao.png"}}}},
	}}
}

func writeSpiritTestManifest(t *testing.T, root string, catalog spiritAssets) {
	t.Helper()
	data, err := json.Marshal(catalog)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "manifest.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
}

func newSpiritTestPack(t *testing.T) (string, spiritAssets) {
	t.Helper()
	root := t.TempDir()
	catalog := spiritTestCatalog()
	for _, role := range catalog.Roles {
		writeSpiritTestPNG(t, filepath.Join(root, filepath.FromSlash(role.Portrait)), image.NewGray(image.Rect(0, 0, 2, 2)))
	}
	if err := os.MkdirAll(filepath.Join(root, "voices"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "voices", "fish.wav"), []byte("test asset reference"), 0600); err != nil {
		t.Fatal(err)
	}
	writeSpiritTestManifest(t, root, catalog)
	return root, catalog
}

func TestSpiritCatalogLoadsOnlyValidatedPackReferences(t *testing.T) {
	root, _ := newSpiritTestPack(t)
	a, err := loadSpiritAssets(root)
	if err != nil || a.Root != root || len(a.Roles) != 2 || a.role("hutao").Name != "胡桃" {
		t.Fatalf("catalog=%+v err=%v", a, err)
	}
	path, err := spiritAssetPath(root, a.Roles[0].Portrait)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := readSpiritPNG(path, 4); err != nil {
		t.Fatal(err)
	}
}

func TestSpiritCatalogRejectsInvalidSchema(t *testing.T) {
	cases := []struct {
		name string
		edit func(*spiritAssets)
	}{
		{"unsupported-version", func(a *spiritAssets) { a.Version = 2 }},
		{"no-roles", func(a *spiritAssets) { a.Roles = nil }},
		{"unsafe-role", func(a *spiritAssets) { a.Roles[0].ID = "../escape" }},
		{"duplicate-role", func(a *spiritAssets) { a.Roles[1].ID = "fish" }},
		{"missing-name", func(a *spiritAssets) { a.Roles[0].Name = "" }},
		{"oversized-name", func(a *spiritAssets) { a.Roles[0].Name = strings.Repeat("鱼", 25) }},
		{"unknown-family", func(a *spiritAssets) {
			a.Roles[0].Scenes = map[string]map[string][]string{"other": {"idle": {"images/fish.png"}}}
		}},
		{"unknown-state", func(a *spiritAssets) {
			a.Roles[0].Scenes = map[string]map[string][]string{"universal": {"unknown": {"images/fish.png"}}}
		}},
		{"empty-frames", func(a *spiritAssets) { a.Roles[0].Scenes["universal"]["printing"] = nil }},
		{"too-many-frames", func(a *spiritAssets) {
			a.Roles[0].Scenes["universal"]["printing"] = []string{"images/fish.png", "images/fish.png", "images/fish.png"}
		}},
		{"unknown-voice-event", func(a *spiritAssets) { a.Roles[0].Voices = map[string]string{"unknown": "voices/fish.wav"} }},
		{"missing-portrait", func(a *spiritAssets) { a.Roles[0].Portrait = "images/missing.png" }},
		{"portrait-directory", func(a *spiritAssets) { a.Roles[0].Portrait = "images" }},
		{"frame-directory", func(a *spiritAssets) { a.Roles[0].Scenes["universal"]["printing"] = []string{"images"} }},
		{"voice-directory", func(a *spiritAssets) { a.Roles[0].Voices["printing"] = "voices" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, catalog := newSpiritTestPack(t)
			tc.edit(&catalog)
			writeSpiritTestManifest(t, root, catalog)
			if _, err := loadSpiritAssets(root); err == nil {
				t.Fatal("invalid catalog accepted")
			}
		})
	}
}

func TestSpiritAssetPathRejectsTraversalAndNoncanonicalPaths(t *testing.T) {
	root, _ := newSpiritTestPack(t)
	for _, path := range []string{"", ".", "..", "../outside.png", "images/../../outside.png", "images/../images/fish.png", "/images/fish.png", "images\\fish.png", "./images/fish.png", "images//fish.png", "images/fish.png\n", "images/fish.png\r", "images/fish.png\x00"} {
		t.Run(path, func(t *testing.T) {
			if _, err := spiritAssetPath(root, path); err == nil {
				t.Fatalf("unsafe reference accepted: %q", path)
			}
		})
	}
}

func TestSpiritAssetPathRejectsSymlinkEscape(t *testing.T) {
	root, catalog := newSpiritTestPack(t)
	outside := filepath.Join(t.TempDir(), "outside.png")
	writeSpiritTestPNG(t, outside, image.NewGray(image.Rect(0, 0, 1, 1)))
	link := filepath.Join(root, "images", "outside.png")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink creation unavailable on this host: %v", err)
	}
	if _, err := spiritAssetPath(root, "images/outside.png"); err == nil {
		t.Fatal("symlink to outside the pack accepted")
	}
	catalog.Roles[0].Portrait = "images/outside.png"
	writeSpiritTestManifest(t, root, catalog)
	if _, err := loadSpiritAssets(root); err == nil {
		t.Fatal("catalog containing escaped symlink accepted")
	}
	// Resolve every component, not just a possible symlink at the final filename.
	dirLink := filepath.Join(root, "images", "outside-directory")
	if err := os.Symlink(filepath.Dir(outside), dirLink); err != nil {
		t.Fatal(err)
	}
	if _, err := spiritAssetPath(root, "images/outside-directory/outside.png"); err == nil {
		t.Fatal("ancestor directory symlink escaped the pack")
	}
}

func TestSpiritPNGWriterDoesNotReplaceExistingAsset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "existing.png")
	writeSpiritTestPNG(t, path, image.NewGray(image.Rect(0, 0, 2, 2)))
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeSpiritPNG(path, image.NewGray(image.Rect(0, 0, 3, 3))); err == nil {
		t.Fatal("existing asset was overwritten")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("existing asset changed on failed write: %v", err)
	}
}

func TestSpiritCatalogRejectsOversizedAndTrailingJSON(t *testing.T) {
	root, catalog := newSpiritTestPack(t)
	valid, err := json.Marshal(catalog)
	if err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"{}", " trailing-invalid-json"} {
		if err := os.WriteFile(filepath.Join(root, "manifest.json"), append(append([]byte(nil), valid...), suffix...), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadSpiritAssets(root); err == nil {
			t.Fatalf("trailing JSON accepted: %q", suffix)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "manifest.json"), bytes.Repeat([]byte(" "), (2<<20)+1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadSpiritAssets(root); err == nil {
		t.Fatal("oversized manifest accepted")
	}
}

func TestSpiritPNGRejectsPixelBudgetHugeDimensionsAndMalformedData(t *testing.T) {
	root := t.TempDir()
	valid := filepath.Join(root, "valid.png")
	writeSpiritTestPNG(t, valid, image.NewGray(image.Rect(0, 0, 16, 16)))
	if _, err := readSpiritPNG(valid, 256); err != nil {
		t.Fatal(err)
	}
	if _, err := readSpiritPNG(valid, 255); err == nil {
		t.Fatal("pixel budget exceeded without rejection")
	}
	wide := filepath.Join(root, "too-wide.png")
	writeSpiritTestPNG(t, wide, image.NewGray(image.Rect(0, 0, 8193, 1)))
	if _, err := readSpiritPNG(wide, 20<<20); err == nil {
		t.Fatal("over-limit width accepted")
	}
	bad := filepath.Join(root, "not-a-png.png")
	if err := os.WriteFile(bad, []byte("not a PNG"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readSpiritPNG(bad, 256); err == nil {
		t.Fatal("non-PNG accepted")
	}
	data, err := os.ReadFile(valid)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, data[:len(data)/2], 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readSpiritPNG(bad, 256); err == nil {
		t.Fatal("truncated PNG accepted")
	}
	large := filepath.Join(root, "large.png")
	f, err := os.Create(large)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate((16 << 20) + 1); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()
	if _, err := readSpiritPNG(large, 20<<20); err == nil {
		t.Fatal("over-limit file size accepted")
	}
}

func TestSpiritContainCompositesAlphaOnWhiteAndKeepsSourceBounds(t *testing.T) {
	src := image.NewNRGBA(image.Rect(10, 20, 15, 21))
	for i, pixel := range []color.NRGBA{{R: 255, A: 0}, {A: 128}, {R: 128, G: 128, B: 128, A: 255}, {A: 255}, {R: 255, G: 255, B: 255, A: 255}} {
		src.SetNRGBA(10+i, 20, pixel)
	}
	before := append([]byte(nil), src.Pix...)
	got := containSpiritImage(src, 5, 3)
	for y := 0; y < 3; y++ {
		for x := 0; x < 5; x++ {
			want := byte(255)
			if y == 1 {
				want = []byte{255, 127, 128, 0, 255}[x]
			}
			v := got.GrayAt(x, y).Y
			if delta := int(v) - int(want); delta < -1 || delta > 1 {
				t.Fatalf("(%d,%d) gray=%d want=%d", x, y, v, want)
			}
		}
	}
	if !bytes.Equal(before, src.Pix) {
		t.Fatal("source pixels were modified")
	}
}

func TestSpiritContainPreservesAspectRatioWithoutCropping(t *testing.T) {
	src := image.NewGray(image.Rect(0, 0, 2, 4))
	got := containSpiritImage(src, 8, 8)
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			want := byte(255)
			if x >= 2 && x < 6 {
				want = 0
			}
			if got.GrayAt(x, y).Y != want {
				t.Fatalf("incorrect containment at (%d,%d)", x, y)
			}
		}
	}
}
