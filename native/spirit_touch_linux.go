// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
//go:build linux

package main

import (
	"encoding/binary"
	"errors"
	"os"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

type spiritTouchDevice struct {
	file         *os.File
	cal          touchCalibration
	xCode, yCode uint16
	fd           uintptr
}

func querySpiritABS(fd uintptr, code uint16) (touchABSInfo, error) {
	var data [24]byte
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, uintptr(0x80184540)+uintptr(code), uintptr(unsafe.Pointer(&data[0])))
	if errno != 0 {
		return touchABSInfo{}, errno
	}
	return decodeTouchABSInfo(data[:])
}
func openSpiritTouch(path string) (*spiritTouchDevice, error) {
	if !strings.HasPrefix(path, "/dev/input/event") {
		return nil, errors.New("invalid touchscreen device")
	}
	if _, err := strconv.Atoi(strings.TrimPrefix(path, "/dev/input/event")); err != nil {
		return nil, errors.New("invalid touchscreen device")
	}
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		file.Close()
		return nil, errors.New("touchscreen is not an input character device")
	}
	fd := file.Fd()
	if err := syscall.SetNonblock(int(fd), true); err != nil {
		file.Close()
		return nil, err
	}
	for _, axes := range [][2]uint16{{53, 54}, {0, 1}} {
		x, xe := querySpiritABS(fd, axes[0])
		y, ye := querySpiritABS(fd, axes[1])
		cal := touchCalibration{MinX: x.Minimum, MaxX: x.Maximum, MinY: y.Minimum, MaxY: y.Maximum}
		if xe == nil && ye == nil && cal.valid() {
			return &spiritTouchDevice{file: file, cal: cal, xCode: axes[0], yCode: axes[1], fd: fd}, nil
		}
	}
	file.Close()
	return nil, errors.New("touchscreen absolute coordinate range unavailable")
}
func (d *spiritTouchDevice) sampleAxes() (inputEvent, inputEvent, error) {
	x, err := querySpiritABS(d.fd, d.xCode)
	if err != nil {
		return inputEvent{}, inputEvent{}, err
	}
	y, err := querySpiritABS(d.fd, d.yCode)
	if err != nil {
		return inputEvent{}, inputEvent{}, err
	}
	return inputEvent{Type: 3, Code: d.xCode, Value: x.Value}, inputEvent{Type: 3, Code: d.yCode, Value: y.Value}, nil
}
func (d *spiritTouchDevice) next() (inputEvent, error) {
	var b [16]byte
	n, err := syscall.Read(int(d.fd), b[:])
	if err != nil {
		return inputEvent{}, err
	}
	if n != 16 {
		return inputEvent{}, errors.New("incomplete touchscreen event")
	}
	return inputEvent{Type: binary.LittleEndian.Uint16(b[8:10]), Code: binary.LittleEndian.Uint16(b[10:12]), Value: int32(binary.LittleEndian.Uint32(b[12:16]))}, nil
}
func spiritTouchWouldBlock(err error) bool {
	return errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EINTR)
}
