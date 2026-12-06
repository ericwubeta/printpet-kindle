// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 EricWU and contributors
//go:build !linux

package main

import "context"

// Host tests retain the existing regular-file runner. This does not simulate or
// claim to verify Linux FIFO behavior.
func startSpiritPCMSource(_ context.Context, rawPath, _ string) (string, func() error, error) {
	return rawPath, func() error { return nil }, nil
}
