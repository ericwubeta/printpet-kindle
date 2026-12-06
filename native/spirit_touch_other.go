// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
//go:build !linux

package main

import (
	"errors"
	"os"
)

type spiritTouchDevice struct {
	file         *os.File
	cal          touchCalibration
	xCode, yCode uint16
}

func openSpiritTouch(string) (*spiritTouchDevice, error) {
	return nil, errors.New("real touchscreen requires Kindle Linux")
}
func (d *spiritTouchDevice) sampleAxes() (inputEvent, inputEvent, error) {
	return inputEvent{}, inputEvent{}, errors.New("touchscreen unavailable")
}
func (d *spiritTouchDevice) next() (inputEvent, error) {
	return inputEvent{}, errors.New("touchscreen unavailable")
}
func spiritTouchWouldBlock(error) bool { return false }
