// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"bytes"
	"encoding/binary"
	"io"
	"testing"
)

func pack(events ...inputEvent) []byte {
	var data []byte
	for _, e := range events {
		b := make([]byte, 16)
		binary.LittleEndian.PutUint16(b[8:], e.Type)
		binary.LittleEndian.PutUint16(b[10:], e.Code)
		binary.LittleEndian.PutUint32(b[12:], uint32(e.Value))
		data = append(data, b...)
	}
	return data
}

func TestSynchronizationReleaseAndPositionAreNotPresses(t *testing.T) {
	// The old "dd count=1; test -s" reader accepted every one of these.
	for _, e := range []inputEvent{{0, 0, 0}, {1, 330, 0}, {3, 57, -1}, {3, 24, 0}, {3, 58, 0}, {3, 53, 183}, {3, 54, 412}} {
		if isPress(e) {
			t.Fatalf("false touch: %+v", e)
		}
	}
}
func TestRealPresses(t *testing.T) {
	for _, e := range []inputEvent{{1, 330, 1}, {3, 57, 0}, {3, 57, 42}, {3, 24, 9}, {3, 58, 1}} {
		if !isPress(e) {
			t.Fatalf("missed press: %+v", e)
		}
	}
}
func TestMixedEventStreamWaitsForActualPress(t *testing.T) {
	e, n, err := waitPress(bytes.NewReader(pack(inputEvent{0, 0, 0}, inputEvent{3, 57, -1}, inputEvent{3, 53, 180}, inputEvent{1, 330, 1})), func() bool { return true })
	if err != nil || n != 3 || e != (inputEvent{1, 330, 1}) {
		t.Fatalf("%+v %d %v", e, n, err)
	}
}
func TestLaunchGestureIsIgnoredUntilArmed(t *testing.T) {
	calls := 0
	e, n, err := waitPress(bytes.NewReader(pack(inputEvent{1, 330, 1}, inputEvent{1, 330, 0}, inputEvent{3, 57, 0})), func() bool { calls++; return calls > 1 })
	if err != nil || n != 2 || e.Code != 57 {
		t.Fatalf("%+v %d %v", e, n, err)
	}
}
func TestTruncatedInputCannotBecomeTouch(t *testing.T) {
	_, _, err := waitPress(bytes.NewReader(make([]byte, 15)), func() bool { return true })
	if err != io.ErrUnexpectedEOF {
		t.Fatal(err)
	}
}
