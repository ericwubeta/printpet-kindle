// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

type directoryTransport func(*http.Request) (*http.Response, error)

func (rt directoryTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return rt(r)
}

func TestPrinterDirectoryKeepsPrimaryAtTheEightPrinterLimit(t *testing.T) {
	var rows []map[string]string
	for i := 10; i >= 1; i-- {
		rows = append(rows, map[string]string{"dev_id": fmt.Sprintf("PRINTER%02d", i), "name": fmt.Sprintf("Printer %02d", i)})
	}
	rows = append(rows, rows[0], map[string]string{"dev_id": "embedded/slash", "name": "Invalid"})
	body, err := json.Marshal(map[string]any{"data": map[string]any{"devices": rows}})
	if err != nil {
		t.Fatal(err)
	}
	cred := printerCredentials{Serial: "PRINTER10", Name: "我的打印机", Token: "fake-token", Region: "china"}
	client := &http.Client{Transport: directoryTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || r.URL.String() != "https://api.bambulab.cn/v1/iot-service/api/user/bind" ||
			r.Header.Get("Authorization") != "Bearer fake-token" || !strings.HasPrefix(r.UserAgent(), "PrintPet-Kindle/") {
			t.Fatalf("unexpected directory request: %s %s", r.Method, r.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
	})}
	directory, err := fetchPrinterDirectory(context.Background(), client, cred)
	if err != nil {
		t.Fatal(err)
	}
	fleet := newPrinterFleet()
	before := fleet.configure(cred, nil, "读取中", false)
	after := fleet.configure(cred, directory, "", true)
	if after.total != 10 || len(after.printers) != 8 || after.printers[0].Serial != cred.Serial ||
		after.printers[0].Name != cred.Name || after.printers[0].store != before.printers[0].store {
		t.Fatalf("the existing binding or eight-printer limit changed: %+v", after)
	}
	if after.printers[1].Serial != "PRINTER01" || after.printers[7].Serial != "PRINTER07" {
		t.Fatal("additional printers were not selected in stable order")
	}
	if next := fleet.configure(cred, directory, "", false); next.printers[0].store == before.printers[0].store {
		t.Fatal("status was carried over across accounts")
	}
	now := time.Now()
	if !fleet.requestRefresh(now) || fleet.requestRefresh(now.Add(time.Second)) {
		t.Fatal("directory refresh was not rate limited")
	}
}

func TestPrinterDirectoryRejectsMissingListButAcceptsEmptyList(t *testing.T) {
	if _, err := decodePrinterDirectory(strings.NewReader(`{"data":{}}`)); err == nil {
		t.Fatal("missing list was treated as an empty account")
	}
	if devices, err := decodePrinterDirectory(strings.NewReader(`{"devices":[]}`)); err != nil || len(devices) != 0 {
		t.Fatalf("empty list was not accepted: %v %v", devices, err)
	}
}

func TestOnePrinterSessionRoutesEightTopicsAndIsolatesRefusal(t *testing.T) {
	for _, rejected := range []int{-1, 3} {
		t.Run(fmt.Sprintf("rejected_%d", rejected), func(t *testing.T) {
			client, broker := net.Pipe()
			defer broker.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if err := broker.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
				t.Fatal(err)
			}
			printers := make([]fleetPrinter, 8)
			for i := range printers {
				printers[i] = fleetPrinter{
					cloudPrinter: cloudPrinter{Serial: fmt.Sprintf("TEST%04d", i+1)},
					store:        &printerStore{configured: true},
				}
			}
			done := make(chan error, 1)
			go func() {
				done <- runPrinterSession(ctx, client, printerCredentials{Username: "test-user", Token: "fake-token"}, printers, false)
			}()
			reader := bufio.NewReader(broker)
			send := func(header byte, packet []byte) {
				t.Helper()
				if _, err := broker.Write(mqttPacket(header, packet)); err != nil {
					t.Fatal(err)
				}
			}
			read := func(want byte) []byte {
				t.Helper()
				h, body, err := readMQTT(reader)
				if err != nil || h != want {
					t.Fatalf("expected MQTT packet %02x, got %02x, %v", want, h, err)
				}
				return body
			}
			publish := func(index, progress int) {
				t.Helper()
				topic := "device/" + printers[index].Serial + "/report"
				payload := fmt.Sprintf(`{"print":{"gcode_state":"RUNNING","mc_percent":%d}}`, progress)
				send(0x30, append(mqttString(topic), payload...))
			}
			read(0x10)
			send(0x20, []byte{0, 0})
			for i, printer := range printers {
				got := read(0x82)
				want := append([]byte{0, byte(i + 1)}, mqttString("device/"+printer.Serial+"/report")...)
				if string(got) != string(append(want, 0)) {
					t.Fatalf("incorrect or non-exact subscription for printer %d", i+1)
				}
				if i == 0 {
					publish(i, 19) // A valid report may precede SUBACK.
				}
				ack := byte(0)
				if i == rejected {
					ack = 0x80
				}
				send(0x90, []byte{0, byte(i + 1), ack})
			}
			want := append(mqttString("device/TEST0001/request"), `{"pushing":{"command":"pushall"}}`...)
			if got := read(0x30); string(got) != string(want) {
				t.Fatal("the first request was not the primary printer's fixed status query")
			}
			if first := printers[0].store.view(time.Now()); first.Progress == nil || *first.Progress != 19 {
				t.Fatal("report sent before SUBACK was lost")
			}
			for i := 0; i < len(printers); i++ {
				publish(i, i+40)
			}
			limit := time.Now().Add(250 * time.Millisecond)
			for {
				last := printers[7].store.view(time.Now())
				if last.Progress != nil {
					break
				}
				if time.Now().After(limit) {
					t.Fatal("final printer did not receive telemetry")
				}
				time.Sleep(time.Millisecond)
			}
			for i, printer := range printers {
				view := printer.store.view(time.Now())
				if i == rejected {
					if view.Connected || view.Progress != nil || view.Error == "" {
						t.Fatalf("rejected subscription still received data: %+v", view)
					}
					continue
				}
				if view.Stale || view.Progress == nil || *view.Progress != float64(i+40) {
					t.Fatalf("incorrect progress for printer %d: %+v", i+1, view)
				}
			}
			cancel()
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("shared session did not stop")
			}
		})
	}
}

func TestSpiritPrinterOverviewPagesAndSwitchesExactPrinter(t *testing.T) {
	now := time.Now()
	u := &spiritUI{Page: "home", Monitoring: true}
	var fleet fleetSnapshot
	var views []printerView
	for i := 1; i <= 8; i++ {
		fleet.printers = append(fleet.printers, fleetPrinter{cloudPrinter: cloudPrinter{
			Serial: fmt.Sprintf("TEST%04d", i), Name: fmt.Sprintf("Printer-%d", i),
		}})
		views = append(views, printerView{State: "RUNNING", Label: "打印中", Progress: spiritTestNumber(float64(i * 10))})
	}
	fleet.total = 8
	if action, _ := u.tap(touchPoint{290, 760}, printerView{}); action != "navigate" || u.Page != "devices" {
		t.Fatal("the device screen is not accessible from home")
	}
	u.DisplayedFleet = fleet
	first := spiritPlanText(u.planDevices(fleet, views))
	if !strings.Contains(first, "Printer-4") || strings.Contains(first, "Printer-5") {
		t.Fatal("incorrect first page")
	}
	if action, _ := u.tap(touchPoint{470, 680}, printerView{}); action != "navigate" || u.DevicePage != 1 {
		t.Fatal("next page is not accessible")
	}
	plan := u.planDevices(fleet, views)
	second := spiritPlanText(plan)
	if !strings.Contains(second, "Printer-8") || !strings.Contains(second, "80%") || strings.Contains(second, "Printer-4") {
		t.Fatal("incorrect second page")
	}
	for _, run := range plan {
		if run.X < 0 || run.Y < 0 || run.X+run.W > 600 || run.Y+run.H > 800 {
			t.Fatalf("out-of-bounds device layout at %v: %+v", now, run)
		}
	}
	if action, _ := u.tap(touchPoint{415, 470}, printerView{}); action != "printer_changed" ||
		u.Page != "details" || u.SelectedDevice != "TEST0008" || !u.DeviceDetails {
		t.Fatal("last card opened the wrong printer")
	}
	if action, _ := u.tap(touchPoint{80, 760}, printerView{}); action != "navigate" || u.Page != "devices" || u.DevicePage != 1 {
		t.Fatal("return from detail lost the device page")
	}
	if action, _ := u.tap(touchPoint{100, 680}, printerView{}); action != "navigate" || u.DevicePage != 0 {
		t.Fatal("previous page is not accessible")
	}
	if action, _ := u.tap(touchPoint{160, 190}, printerView{}); action != "printer_changed" || u.SelectedDevice != "TEST0001" {
		t.Fatal("initially bound printer cannot be selected again")
	}
}
