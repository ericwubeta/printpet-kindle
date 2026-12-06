// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func exampleConfig() screenConfig {
	return screenConfig{Title: "信息屏", Mode: "single", Primary: "shanghai", WeatherMinutes: 30, Cities: []city{{ID: "shanghai", Name: "上海", Latitude: 31.2304, Longitude: 121.4737, Timezone: "Asia/Shanghai"}}, Layout: []module{{ID: "date", X: 28, Y: 26, W: 544, H: 190, Scale: 1, Visible: true}}}
}
func TestIndependentLayoutBounds(t *testing.T) {
	c := exampleConfig()
	if validateScreen(c) != nil {
		t.Fatal("valid config rejected")
	}
	c.Layout[0].Y = 700
	if validateScreen(c) == nil {
		t.Fatal("footer overlap accepted")
	}
}
func TestIndependentStaleCache(t *testing.T) {
	now := time.Now()
	r := weatherRecord{Fetched: now.Add(-31 * time.Minute)}
	if staleWeather(r, now, 30) {
		t.Fatal("grace period")
	}
	r.Error = "offline"
	if !staleWeather(r, now, 30) {
		t.Fatal("offline data not marked")
	}
}
func TestIndependentDateChangesWithoutPC(t *testing.T) {
	c := exampleConfig()
	s := &weatherStore{Records: map[string]weatherRecord{}}
	now := time.Date(2026, 10, 23, 12, 0, 0, 0, time.UTC)
	a := planScreen(c, s, now)
	b := planScreen(c, s, now.Add(time.Minute))
	if a[1].Text == b[1].Text {
		t.Fatal("clock unchanged")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestIndependentWeatherValidation(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != "api.open-meteo.com" {
			t.Fatal("unexpected destination")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"current":{}}`)), Header: http.Header{}}, nil
	})}
	if _, e := fetchWeather(context.Background(), client, exampleConfig().Cities[0]); e == nil {
		t.Fatal("empty weather accepted")
	}
}
func TestIndependentHTTPSVerification(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer server.Close()
	client := &http.Client{Timeout: time.Second}
	if _, e := client.Get(server.URL); e == nil {
		t.Fatal("untrusted certificate accepted")
	}
}
