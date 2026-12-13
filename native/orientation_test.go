// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOrientationRotationAndTouchMappingAreExactInverses(t *testing.T) {
	for _, orient := range []string{orientationPortrait, orientationLandscapeLeft, orientationLandscapeRight} {
		w, h := canvasSize(orient)
		src := image.NewGray(image.Rect(0, 0, w, h))
		samples := []struct {
			p   touchPoint
			val uint8
		}{
			{touchPoint{0, 0}, 17},
			{touchPoint{w - 1, 0}, 53},
			{touchPoint{0, h - 1}, 109},
			{touchPoint{w - 1, h - 1}, 181},
			{touchPoint{w / 3, h / 4}, 211},
			{touchPoint{w*2/3 + 5, h*3/4 - 7}, 241},
		}
		for _, s := range samples {
			src.SetGray(s.p.X, s.p.Y, color.Gray{Y: s.val})
		}
		phys := rotateCanvasToPhysical(src, orient)
		if phys.Bounds().Dx() != physicalScreenWidth || phys.Bounds().Dy() != physicalScreenHeight {
			t.Fatalf("%s physical size=%v, want 600x800", orient, phys.Bounds())
		}
		for _, s := range samples {
			found := 0
			var hit touchPoint
			for py := 0; py < physicalScreenHeight; py++ {
				for px := 0; px < physicalScreenWidth; px++ {
					if phys.GrayAt(px, py).Y == s.val {
						found++
						hit = touchPoint{X: px, Y: py}
					}
				}
			}
			if found != 1 {
				t.Fatalf("%s sample %v pixel count=%d", orient, s.p, found)
			}
			got := mapPhysicalTouchToLogical(hit, orient)
			if got != s.p {
				t.Fatalf("%s inverse mismatch: logical %v -> physical %v -> mapped %v", orient, s.p, hit, got)
			}
		}
	}
	// Verify charging port edge placement explicitly:
	// On KT3, the charging port sits on physical bottom edge (py = 799).
	// landscape_left: physical bottom (py = 799) must be logical left edge (lx = 0).
	if p := mapPhysicalTouchToLogical(touchPoint{X: 300, Y: 799}, orientationLandscapeLeft); p.X != 0 || p.Y != 300 {
		t.Fatalf("landscape_left charging edge mapped to %v, want (0,300)", p)
	}
	// landscape_right: physical bottom (py = 799) must be logical right edge (lx = 799).
	if p := mapPhysicalTouchToLogical(touchPoint{X: 300, Y: 799}, orientationLandscapeRight); p.X != 799 || p.Y != 299 {
		t.Fatalf("landscape_right charging edge mapped to %v, want (799,299)", p)
	}
}

func TestPreferencesBackwardCompatibleAndValidatesOrientation(t *testing.T) {
	a := spiritTestCatalog()
	path := filepath.Join(t.TempDir(), "preferences.json")
	legacy := []byte(`{"version":1,"role":"fish","art":"scene","motion":true,"sound":true,"volume":55}`)
	if err := os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	got, ok := loadSpiritPreferences(path, &a)
	if !ok || got.Orientation != orientationPortrait || got.Volume != 55 || !got.Sound {
		t.Fatalf("legacy preferences load failed: ok=%v got=%+v", ok, got)
	}
	got.Orientation = orientationLandscapeLeft
	if err := saveSpiritPreferences(path, got, &a); err != nil {
		t.Fatal(err)
	}
	reloaded, ok := loadSpiritPreferences(path, &a)
	if !ok || reloaded.Orientation != orientationLandscapeLeft {
		t.Fatalf("orientation did not persist: ok=%v got=%+v", ok, reloaded)
	}
	bad := got
	bad.Orientation = "upside_down"
	if validSpiritPreferences(bad, &a) {
		t.Fatal("invalid orientation accepted")
	}
}

func TestSettingsOrientationToggleCyclesAndPersistsAcrossPortraitAndLandscape(t *testing.T) {
	a := spiritSixRoleTestAssets(t)
	path := filepath.Join(t.TempDir(), "preferences.json")
	u := newSpiritUI(a, path, true)
	u.Page = "settings"

	// Portrait -> Landscape Left
	if action, err := u.tap(touchPoint{200, 620}, printerView{}); err != nil || action != "settings_changed" || u.Preferences.Orientation != orientationLandscapeLeft {
		t.Fatalf("portrait->left failed: action=%q err=%v prefs=%+v", action, err, u.Preferences)
	}
	// Landscape Left -> Landscape Right
	if action, err := u.tap(touchPoint{180, 110}, printerView{}); err != nil || action != "settings_changed" || u.Preferences.Orientation != orientationLandscapeRight {
		t.Fatalf("left->right failed: action=%q err=%v prefs=%+v", action, err, u.Preferences)
	}
	// Landscape Right -> Portrait
	if action, err := u.tap(touchPoint{180, 110}, printerView{}); err != nil || action != "settings_changed" || u.Preferences.Orientation != orientationPortrait {
		t.Fatalf("right->portrait failed: action=%q err=%v prefs=%+v", action, err, u.Preferences)
	}
}

func TestLandscapePlansStayWithin800x600AndSupportFullNavigation(t *testing.T) {
	a := spiritSixRoleTestAssets(t)
	path := filepath.Join(t.TempDir(), "preferences.json")
	u := newSpiritUI(a, path, true)
	u.Preferences.Orientation = orientationLandscapeLeft
	c := exampleConfig()
	c.PrinterModel = "X2D"
	now := time.Date(2026, 12, 13, 20, 8, 0, 0, time.UTC)
	weather := &weatherStore{Records: map[string]weatherRecord{}}

	for _, tc := range []struct {
		state, label string
		stale        bool
		code         uint32
	}{
		{"RUNNING", "打印中", false, 0}, {"IDLE", "空闲", false, 0}, {"PAUSE", "已暂停", false, 0},
		{"PAUSE", "缺料", false, 0x03008015}, {"FAILED", "打印失败", false, 0}, {"FINISH", "打印完成", false, 0},
		{"RUNNING", "数据过期", true, 0},
	} {
		for _, page := range []string{"home", "details", "roles", "settings"} {
			u.Page = page
			p := spiritUITestPrinter(now)
			p.State, p.Stale, p.PrintError = tc.state, tc.stale, tc.code
			if tc.state == "IDLE" {
				p.Label = "空闲"
			}
			if tc.state == "PAUSE" {
				p.Label = "已暂停"
			}
			plan := u.plan(c, weather, now, p)
			for _, run := range plan {
				if run.X < 0 || run.Y < 0 || run.W < 1 || run.H < 1 || run.X+run.W > 800 || run.Y+run.H > 600 {
					t.Fatalf("landscape %s/%s off 800x600 canvas: %+v", tc.state, page, run)
				}
			}
			text := spiritPlanText(plan)
			if page == "home" {
				for _, want := range []string{tc.label, "PLA Basic", "玉石白", "62% 约620g", "A1", "B4"} {
					if !strings.Contains(text, want) {
						t.Fatalf("landscape home %s missing %q: %s", tc.state, want, text)
					}
				}
			} else if page == "roles" {
				for _, role := range a.Roles {
					if !strings.Contains(text, role.Name) {
						t.Fatalf("landscape roles missing %s", role.Name)
					}
				}
			} else if page == "settings" {
				if !strings.Contains(text, "屏幕方向") || !strings.Contains(text, "横屏(左充)") {
					t.Fatalf("landscape settings missing orientation option: %s", text)
				}
			}
		}
	}

	// Landscape devices overview 2x2 paging and card selection
	var fleet fleetSnapshot
	var views []printerView
	for i := 1; i <= 8; i++ {
		fleet.printers = append(fleet.printers, fleetPrinter{cloudPrinter: cloudPrinter{
			Serial: fmt.Sprintf("TEST%04d", i), Name: fmt.Sprintf("Printer-%d", i),
		}})
		views = append(views, printerView{State: "RUNNING", Label: "打印中", Progress: spiritTestNumber(float64(i * 10)), Job: "桌面收纳盒"})
	}
	fleet.total = 8
	u.Page = "home"
	u.DisplayedFleet = fleet
	// Footer has 5 buttons across 800px (160px each): roles, settings, devices, details, exit
	if action, _ := u.tap(touchPoint{400, 560}, printerView{}); action != "navigate" || u.Page != "devices" {
		t.Fatalf("landscape home->devices failed: %q %s", action, u.Page)
	}
	plan := u.planDevices(fleet, views)
	for _, run := range plan {
		if run.X < 0 || run.Y < 0 || run.W < 1 || run.H < 1 || run.X+run.W > 800 || run.Y+run.H > 600 {
			t.Fatalf("landscape devices off 800x600 canvas: %+v", run)
		}
	}
	if action, _ := u.tap(touchPoint{680, 500}, printerView{}); action != "navigate" || u.DevicePage != 1 {
		t.Fatalf("landscape devices next page failed: %q page=%d", action, u.DevicePage)
	}
	// Tap 4th card on page 2 (bottom-right card: x=410..780, y=278..460)
	if action, _ := u.tap(touchPoint{560, 360}, printerView{}); action != "printer_changed" || u.SelectedDevice != "TEST0008" || u.Page != "details" {
		t.Fatalf("landscape devices card select failed: %q %s %s", action, u.SelectedDevice, u.Page)
	}

	// Landscape role picker: tap home artwork -> select 6th role (bottom-right in 3x2 grid)
	u.Page = "home"
	if action, _ := u.tap(touchPoint{160, 220}, printerView{}); action != "navigate" || u.Page != "roles" {
		t.Fatalf("landscape home artwork tap failed: %q %s", action, u.Page)
	}
	if action, err := u.tap(touchPoint{650, 380}, printerView{}); err != nil || action != "role_changed" || u.Preferences.Role != "hutao" || u.Page != "home" {
		t.Fatalf("landscape 6th role select failed: %q %v %s %s", action, err, u.Preferences.Role, u.Page)
	}
}

func testHostChineseFont() string {
	for _, candidate := range []string{
		`C:\Windows\Fonts\Deng.ttf`,
		`C:\Windows\Fonts\simhei.ttf`,
		`/var/local/font/mnt/zh-Hans_font/fonts/STYuanMedium.ttf`,
	} {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

func TestFullFrameLandscapeRenderOutputs600x800PhysicalPNGInSingleFBInkCall(t *testing.T) {
	fontPath := testHostChineseFont()
	if fontPath == "" {
		t.Skip("no local TTF font available for full-frame rasterization test")
	}
	c := exampleConfig()
	c.PrinterModel = "X2D"
	now := time.Date(2026, 12, 13, 20, 8, 0, 0, time.UTC)
	weather := &weatherStore{Records: map[string]weatherRecord{}}
	p := spiritUITestPrinter(now)

	// Use a real PNG image fixture so artwork compositing is also exercised.
	root := t.TempDir()
	img := image.NewGray(image.Rect(0, 0, 120, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 120; x++ {
			img.SetGray(x, y, color.Gray{Y: uint8((x + y) % 256)})
		}
	}
	artFile, err := os.Create(filepath.Join(root, "fish.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(artFile, img); err != nil {
		artFile.Close()
		t.Fatal(err)
	}
	artFile.Close()
	a := &spiritAssets{Version: 1, Root: root, Roles: []spiritRole{{
		ID: "fish", Name: "大肥鱼", Portrait: "fish.png",
		Scenes: map[string]map[string][]string{"enclosed": {"printing": {"fish.png"}}},
	}}}
	u := newSpiritUI(a, filepath.Join(t.TempDir(), "preferences.json"), true)
	u.Preferences.Orientation = orientationLandscapeLeft
	plan := u.plan(c, weather, now, p)

	var calls [][]string
	var pngBounds image.Rectangle
	err = drawNativeWithRunnerAndOrientation(plan, orientationLandscapeLeft, true, func(args ...string) error {
		cp := append([]string(nil), args...)
		calls = append(calls, cp)
		for _, arg := range args {
			if strings.HasPrefix(arg, "file=") {
				f, e := os.Open(strings.TrimPrefix(arg, "file="))
				if e != nil {
					return e
				}
				decoded, e := png.Decode(f)
				f.Close()
				if e != nil {
					return e
				}
				pngBounds = decoded.Bounds()
			}
			if arg == "-t" {
				t.Fatal("landscape full-frame render must not invoke fbink -t")
			}
		}
		return nil
	}, fontPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 {
		t.Fatalf("expected 2 fbink calls (image + refresh), got %d: %v", len(calls), calls)
	}
	if pngBounds.Dx() != 600 || pngBounds.Dy() != 800 {
		t.Fatalf("rotated physical PNG size=%v, want 600x800", pngBounds)
	}
}

func TestExportLandscapePreviews(t *testing.T) {
	outDir := os.Getenv("KT3_LANDSCAPE_PREVIEW_DIR")
	if outDir == "" {
		t.Skip("set KT3_LANDSCAPE_PREVIEW_DIR to render visual preview PNGs")
	}
	fontPath := os.Getenv("KT3_PREVIEW_FONT")
	if fontPath == "" {
		fontPath = testHostChineseFont()
	}
	if fontPath == "" {
		t.Fatal("no font available for previews")
	}
	if err := os.MkdirAll(outDir, 0755); err != nil {
		t.Fatal(err)
	}
	spiritsDir := os.Getenv("KT3_PREVIEW_SPIRITS")
	var a *spiritAssets
	var err error
	if spiritsDir != "" {
		a, err = loadSpiritAssets(spiritsDir)
		if err != nil {
			t.Fatalf("load spirits %s: %v", spiritsDir, err)
		}
	} else {
		t.Fatal("KT3_PREVIEW_SPIRITS required")
	}

	loc, _ := time.LoadLocation("Asia/Shanghai")
	now := time.Date(2026, 12, 13, 20, 8, 0, 0, loc)
	c := exampleConfig()
	c.PrinterEnabled = true
	c.PrinterModel = "X2D"
	c.Cities[0].Name = "上海"
	temp := 12.0
	code := 2
	var wd weatherData
	wd.Current.Temperature = &temp
	wd.Current.Code = &code
	wd.Current.Time = "2026-12-13T20:00"
	weather := &weatherStore{Records: map[string]weatherRecord{
		c.Cities[0].ID: {Data: wd, Fetched: now, Signature: signature(c.Cities[0])},
	}}

	p := spiritUITestPrinter(now)
	p.Name = "拓竹 X2D"
	p.HMS = []string{}
	p.External = []amsSlot{{ID: 254, Label: "外置", Material: "PETG HF", ColorName: "曜石黑", Known: true, Occupied: true, Percent: spiritTestNumber(78), Grams: spiritTestNumber(780)}}

	u := newSpiritUI(a, filepath.Join(t.TempDir(), "preferences.json"), true)
	u.Preferences.Orientation = orientationLandscapeLeft

	savePNG := func(name string, img image.Image) {
		f, e := os.Create(filepath.Join(outDir, name))
		if e != nil {
			t.Fatal(e)
		}
		if e := png.Encode(f, img); e != nil {
			f.Close()
			t.Fatal(e)
		}
		if e := f.Close(); e != nil {
			t.Fatal(e)
		}
	}

	// 1. Landscape Home (logical 800x600 + physical rotated 600x800)
	u.Page = "home"
	homePlan := u.plan(c, weather, now, p)
	homeLogical, err := renderFrame(homePlan, orientationLandscapeLeft, fontPath)
	if err != nil {
		t.Fatal(err)
	}
	savePNG("01-landscape-home-800x600.png", homeLogical)
	savePNG("01b-landscape-left-physical-600x800.png", rotateCanvasToPhysical(homeLogical, orientationLandscapeLeft))
	savePNG("01c-landscape-right-physical-600x800.png", rotateCanvasToPhysical(homeLogical, orientationLandscapeRight))

	// 2. Landscape Details
	u.Page = "details"
	detailsLogical, err := renderFrame(u.plan(c, weather, now, p), orientationLandscapeLeft, fontPath)
	if err != nil {
		t.Fatal(err)
	}
	savePNG("02-landscape-details-800x600.png", detailsLogical)

	// 3. Landscape Devices (4 printers)
	u.Page = "devices"
	var fleet fleetSnapshot
	var views []printerView
	names := []string{"拓竹 X2D", "A1 mini", "P1S 工作室", "H2D 主力"}
	states := []string{"RUNNING", "FINISH", "IDLE", "PAUSE"}
	labels := []string{"打印中", "打印完成", "空闲", "已暂停"}
	progs := []float64{58, 100, 0, 34}
	for i := 0; i < 4; i++ {
		fleet.printers = append(fleet.printers, fleetPrinter{cloudPrinter: cloudPrinter{
			Serial: fmt.Sprintf("01P00A000%d", i+1), Name: names[i],
		}})
		v := printerView{Name: names[i], State: states[i], Label: labels[i], Job: "桌面收纳盒"}
		if states[i] == "RUNNING" || states[i] == "PAUSE" {
			v.Progress = spiritTestNumber(progs[i])
			v.Remaining = spiritTestNumber(float64(45 * (i + 1)))
		}
		views = append(views, v)
	}
	fleet.total = 4
	devicesLogical, err := renderFrame(u.planDevices(fleet, views), orientationLandscapeLeft, fontPath)
	if err != nil {
		t.Fatal(err)
	}
	savePNG("03-landscape-devices-800x600.png", devicesLogical)

	// 4. Landscape Roles
	u.Page = "roles"
	rolesLogical, err := renderFrame(u.plan(c, weather, now, p), orientationLandscapeLeft, fontPath)
	if err != nil {
		t.Fatal(err)
	}
	savePNG("04-landscape-roles-800x600.png", rolesLogical)

	// 5. Landscape Settings
	u.Page = "settings"
	settingsLogical, err := renderFrame(u.plan(c, weather, now, p), orientationLandscapeLeft, fontPath)
	if err != nil {
		t.Fatal(err)
	}
	savePNG("05-landscape-settings-800x600.png", settingsLogical)

	// 6. Portrait Settings (verify new orientation toggle row fits cleanly)
	u.Preferences.Orientation = orientationPortrait
	u.Page = "settings"
	portraitSettings, err := renderFrame(u.plan(c, weather, now, p), orientationPortrait, fontPath)
	if err != nil {
		t.Fatal(err)
	}
	savePNG("06-portrait-settings-600x800.png", portraitSettings)
}
