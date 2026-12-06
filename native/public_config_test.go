// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPublicExamplesAndExplicitPrinterOptIn(t *testing.T) {
	for _, name := range []string{"config.example.json", "config.ams.example.json"} {
		b, err := os.ReadFile("../examples/" + name)
		if err != nil {
			t.Fatal(err)
		}
		var c screenConfig
		if err := json.Unmarshal(b, &c); err != nil {
			t.Fatal(err)
		}
		if err := validateScreen(c); err != nil {
			t.Fatal(name, err)
		}
		if c.PrinterEnabled != (name == "config.ams.example.json") {
			t.Fatal("printer opt-in default mismatch")
		}
	}
}

func TestInvalidModeAndStyleRejectedBeforeRuntime(t *testing.T) {
	c := exampleConfig()
	c.Mode = "typo"
	if validateScreen(c) == nil {
		t.Fatal("invalid weather mode accepted")
	}
	c.Mode = "single"
	c.Style = "typo"
	if validateScreen(c) == nil {
		t.Fatal("invalid screen style accepted")
	}
}

func TestWindowsBOMCredentialsCanBeRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "credentials.json")
	data := append([]byte{0xef, 0xbb, 0xbf}, []byte(`{"username":"TEST_USERNAME","token":"SECRET_TEST_TOKEN","serial":"SECRET_TEST_SERIAL","region":"china","name":"示例"}`)...)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readPrinterCredentials(path); err != nil {
		t.Fatal(err)
	}
}

func TestPublicCoreDeviceMenuPreservesThePlainHome(t *testing.T) {
	config := exampleConfig()
	config.PrinterEnabled = true
	view := printerView{Name: "第一台", Configured: true, Stale: true}
	ui := &spiritUI{Page: "home", Plain: true, Monitoring: true}
	text := spiritPlanText(ui.plan(config, &weatherStore{}, time.Now(), view))
	if !strings.Contains(text, "设备") || !strings.Contains(text, "详情") || !strings.Contains(text, "退出") {
		t.Fatal("the plain Core screen lost its fleet navigation")
	}
	if action, _ := ui.tap(touchPoint{100, 764}, view); action != "navigate" || ui.Page != "devices" {
		t.Fatal("Core device entry did not open the overview")
	}
	ui.DisplayedFleet.printers = []fleetPrinter{{cloudPrinter: cloudPrinter{Serial: "TEST_FIRST", Name: "第一台"}}}
	if action, _ := ui.tap(touchPoint{120, 160}, view); action != "printer_changed" || ui.Page != "details" {
		t.Fatal("Core device card did not open its detail")
	}
	if action, _ := ui.tap(touchPoint{100, 764}, view); action != "navigate" || ui.Page != "devices" {
		t.Fatal("Core detail did not return to overview")
	}
}
