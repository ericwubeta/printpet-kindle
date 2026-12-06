// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"os"
)

type spiritPCMTraceKey struct{}

func spiritPCMTracing(ctx context.Context) bool {
	enabled, _ := ctx.Value(spiritPCMTraceKey{}).(bool)
	return enabled
}

// prepareSpiritRawPCM produces 44.1 kHz signed 16-bit little-endian stereo.
// The output is newly created, private, and removed on any incomplete result.
func prepareSpiritRawPCM(ctx context.Context, sourceWAV, targetRaw string, volume int) (err error) {
	if ctx == nil {
		return errors.New("audio context unavailable")
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if volume < 0 || volume > 100 {
		return errors.New("audio volume out of range")
	}
	if err = validateSpiritWAV(sourceWAV); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	in, err := os.Open(sourceWAV)
	if err != nil {
		return errors.New("audio source unavailable")
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil || info.Size() > spiritAudioMaxBytes || info.Size() < 44 {
		return errors.New("invalid audio source")
	}
	var channels uint16
	var rate uint32
	var dataStart int64
	var dataBytes uint32
	for offset, count := int64(12), 0; offset < info.Size(); count++ {
		if count >= 1024 {
			return errors.New("invalid audio source")
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		var header [8]byte
		if _, err = in.ReadAt(header[:], offset); err != nil {
			return errors.New("invalid audio source")
		}
		size := binary.LittleEndian.Uint32(header[4:])
		start := offset + 8
		next := start + int64(size) + int64(size%2)
		if next > info.Size() || next < start {
			return errors.New("invalid audio source")
		}
		switch string(header[:4]) {
		case "fmt ":
			if size < 16 || channels != 0 {
				return errors.New("invalid audio source")
			}
			var format [16]byte
			if _, err = in.ReadAt(format[:], start); err != nil {
				return errors.New("invalid audio source")
			}
			channels = binary.LittleEndian.Uint16(format[2:4])
			rate = binary.LittleEndian.Uint32(format[4:8])
			if binary.LittleEndian.Uint16(format[:2]) != 1 || (channels != 1 && channels != 2) || rate == 0 || binary.LittleEndian.Uint16(format[14:16]) != 16 || binary.LittleEndian.Uint16(format[12:14]) != channels*2 || uint64(binary.LittleEndian.Uint32(format[8:12])) != uint64(rate)*uint64(channels)*2 {
				return errors.New("invalid audio source")
			}
		case "data":
			if dataStart != 0 {
				return errors.New("invalid audio source")
			}
			dataStart = start
			dataBytes = size
		}
		offset = next
	}
	if channels == 0 || dataStart == 0 || dataBytes == 0 || dataBytes%uint32(channels*2) != 0 {
		return errors.New("invalid audio source")
	}
	frames := uint64(dataBytes) / uint64(channels*2)
	if frames > uint64(rate)*15 {
		return errors.New("audio source too long")
	}
	outFrames := (frames*44100 + uint64(rate)/2) / uint64(rate)
	if outFrames == 0 {
		outFrames = 1
	}
	if outFrames > 15*44100 {
		return errors.New("audio source too long")
	}
	samples := make([]byte, int(dataBytes))
	for pos := 0; pos < len(samples); {
		if err = ctx.Err(); err != nil {
			return err
		}
		end := min(pos+65536, len(samples))
		if _, err = in.ReadAt(samples[pos:end], dataStart+int64(pos)); err != nil {
			return errors.New("audio source read failed")
		}
		pos = end
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	out, err := os.OpenFile(targetRaw, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errors.New("cannot create raw audio")
	}
	complete := false
	defer func() {
		if closeErr := out.Close(); err == nil && closeErr != nil {
			err = errors.New("audio output close failed")
			complete = false
		}
		if !complete {
			_ = os.Remove(targetRaw)
		}
	}()
	writer := bufio.NewWriterSize(out, 32768)
	var frame [4]byte
	for i := uint64(0); i < outFrames; i++ {
		if i%2048 == 0 {
			if err = ctx.Err(); err != nil {
				return err
			}
		}
		position := i * uint64(rate)
		first := position / 44100
		fraction := int64(position % 44100)
		if first >= frames {
			first = frames - 1
			fraction = 0
		}
		second := first + 1
		if second >= frames {
			second = first
		}
		for ch := uint64(0); ch < 2; ch++ {
			sourceCh := ch
			if channels == 1 {
				sourceCh = 0
			}
			at := func(index uint64) int64 {
				return int64(int16(binary.LittleEndian.Uint16(samples[(index*uint64(channels)+sourceCh)*2:])))
			}
			numerator := (at(first)*(44100-fraction) + at(second)*fraction) * int64(volume)
			const divisor = int64(44100 * 100)
			if numerator >= 0 {
				numerator += divisor / 2
			} else {
				numerator -= divisor / 2
			}
			value := numerator / divisor
			if value > 32767 {
				value = 32767
			}
			if value < -32768 {
				value = -32768
			}
			binary.LittleEndian.PutUint16(frame[ch*2:], uint16(int16(value)))
		}
		if _, err = writer.Write(frame[:]); err != nil {
			return errors.New("audio output write failed")
		}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = writer.Flush(); err != nil {
		return errors.New("audio output write failed")
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	complete = true
	return nil
}
