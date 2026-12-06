// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

const printerFleetLimit = 8
const directoryRefreshInterval = 20 * time.Second

type cloudPrinter struct {
	Serial string
	Name   string
	Model  string
}

type fleetPrinter struct {
	cloudPrinter
	store *printerStore
}

type fleetSnapshot struct {
	// Entries and their metadata remain immutable after a snapshot is published.
	printers []fleetPrinter
	total    int
	notice   string
}

func (s fleetSnapshot) active(serial string) (fleetPrinter, int) {
	for i, printer := range s.printers {
		if printer.Serial == serial {
			return printer, i
		}
	}
	if len(s.printers) > 0 {
		return s.printers[0], 0
	}
	return fleetPrinter{}, -1
}

func validPrinterSerial(serial string) bool {
	if len(serial) < 1 || len(serial) > 64 {
		return false
	}
	for _, ch := range serial {
		if !(ch >= '0' && ch <= '9' || ch >= 'A' && ch <= 'Z' || ch >= 'a' && ch <= 'z' || ch == '_' || ch == '-') {
			return false
		}
	}
	return true
}

func decodePrinterDirectory(body io.Reader) ([]cloudPrinter, error) {
	const maxDirectoryBytes = 2 << 20
	data, err := io.ReadAll(io.LimitReader(body, maxDirectoryBytes+1))
	if err != nil || len(data) > maxDirectoryBytes {
		return nil, errors.New("printer directory could not be read")
	}
	var result struct {
		Devices []json.RawMessage `json:"devices"`
		Data    struct {
			Devices []json.RawMessage `json:"devices"`
		} `json:"data"`
	}
	if err = json.Unmarshal(data, &result); err != nil {
		return nil, errors.New("printer directory format invalid")
	}
	devices := result.Devices
	if devices == nil {
		devices = result.Data.Devices
	}
	if devices == nil {
		return nil, errors.New("printer directory missing")
	}
	var directory []cloudPrinter
	seen := make(map[string]bool)
	for _, item := range devices {
		var row map[string]any
		if json.Unmarshal(item, &row) != nil {
			continue
		}
		serial, _ := row["dev_id"].(string)
		if !validPrinterSerial(serial) || seen[serial] {
			continue
		}
		seen[serial] = true
		model := strings.TrimSpace(cleanPrinter(row["dev_product_name"]))
		if model == "" {
			model = strings.TrimSpace(cleanPrinter(row["dev_model_name"]))
		}
		name := strings.TrimSpace(cleanPrinter(row["name"]))
		if name == "" {
			name = "拓竹打印机"
		}
		directory = append(directory, cloudPrinter{Serial: serial, Name: name, Model: model})
	}
	sort.Slice(directory, func(i, j int) bool {
		if directory[i].Name == directory[j].Name {
			return directory[i].Serial < directory[j].Serial
		}
		return directory[i].Name < directory[j].Name
	})
	return directory, nil
}

func fetchPrinterDirectory(ctx context.Context, client *http.Client, c printerCredentials) ([]cloudPrinter, error) {
	host := "https://api.bambulab.cn"
	if c.Region == "global" {
		host = "https://api.bambulab.com"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, host+"/v1/iot-service/api/user/bind", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("User-Agent", "PrintPet-Kindle/"+standaloneVersion)
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("printer directory unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("printer directory HTTP %d", resp.StatusCode)
	}
	return decodePrinterDirectory(resp.Body)
}

type printerFleet struct {
	mu          sync.Mutex
	current     fleetSnapshot
	refresh     chan struct{}
	nextRefresh time.Time
}

func newPrinterFleet() *printerFleet {
	return &printerFleet{
		current: fleetSnapshot{notice: "正在读取账号设备"},
		refresh: make(chan struct{}, 1),
	}
}

func (f *printerFleet) snapshot() fleetSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.current
}

func (f *printerFleet) requestRefresh(now time.Time) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if now.Before(f.nextRefresh) {
		return false
	}
	f.nextRefresh = now.Add(directoryRefreshInterval)
	select {
	case f.refresh <- struct{}{}:
		return true
	default:
		return false
	}
}

func (f *printerFleet) configure(c printerCredentials, directory []cloudPrinter, notice string, sameAccount bool) fleetSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	previous := make(map[string]*printerStore)
	if sameAccount {
		for _, printer := range f.current.printers {
			previous[printer.Serial] = printer.store
		}
	}
	primary := cloudPrinter{Serial: c.Serial, Name: strings.TrimSpace(cleanPrinter(c.Name))}
	total := 1
	others := make([]cloudPrinter, 0, printerFleetLimit-1)
	for _, printer := range directory {
		if printer.Serial == c.Serial {
			primary.Model = printer.Model
			if primary.Name == "" {
				primary.Name = printer.Name
			}
			continue
		}
		total++
		if len(others) < printerFleetLimit-1 {
			others = append(others, printer)
		}
	}
	if primary.Name == "" {
		primary.Name = "已绑定的打印机"
	}
	result := fleetSnapshot{total: total, notice: notice}
	for _, printer := range append([]cloudPrinter{primary}, others...) {
		store := previous[printer.Serial]
		if store == nil {
			store = &printerStore{configured: true}
		}
		result.printers = append(result.printers, fleetPrinter{cloudPrinter: printer, store: store})
	}
	f.current = result
	return result
}

func (f *printerFleet) worker(ctx context.Context, path string) {
	client := &http.Client{
		Timeout:       7 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}
	var directory []cloudPrinter
	var account, notice string
	lookup := true
	for ctx.Err() == nil {
		c, err := readPrinterCredentials(path)
		if err != nil || !validPrinterSerial(c.Serial) {
			f.mu.Lock()
			f.current = fleetSnapshot{notice: "请先在电脑上连接拓竹账号"}
			f.mu.Unlock()
			account, directory, lookup = "", nil, true
		} else {
			identity := c.Region + "\x00" + c.Username
			if identity != account {
				account, directory, lookup = identity, nil, true
				f.configure(c, nil, "正在读取账号设备", false)
			}
			if lookup {
				f.mu.Lock()
				f.nextRefresh = time.Now().Add(directoryRefreshInterval)
				f.mu.Unlock()
				rows, lookupErr := fetchPrinterDirectory(ctx, client, c)
				notice = ""
				if lookupErr != nil {
					notice = "账号设备列表暂不可用"
				} else {
					directory = rows
				}
				lookup = false
			}
			current := f.configure(c, directory, notice, true)
			if f.runSession(ctx, c, current) {
				lookup = true
				continue
			}
		}
		timer := time.NewTimer(30 * time.Second)
		select {
		case <-ctx.Done():
		case <-f.refresh:
			lookup = true
		case <-timer.C:
			lookup = notice != ""
		}
		timer.Stop()
	}
}

func (f *printerFleet) runSession(ctx context.Context, c printerCredentials, current fleetSnapshot) bool {
	session, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- dialPrinterSession(session, c, current.printers, false) }()
	select {
	case <-ctx.Done():
		cancel()
		<-done
	case <-f.refresh:
		cancel()
		<-done
		for _, printer := range current.printers {
			printer.store.setConnection(false, "")
		}
		return true
	case err := <-done:
		if ctx.Err() == nil {
			label := printerConnectionError(err)
			for _, printer := range current.printers {
				printer.store.setConnection(false, label)
			}
			fmt.Println("BAMBU_CONNECTION_ERROR", label)
		}
	}
	return false
}
