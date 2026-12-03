//go:build windows

package main

import "math"

// freeBytes says there is always room on Windows, where the scheduled backup does not run: the check is for the
// Linux volume the chart mounts.
func freeBytes(string) (int64, error) { return math.MaxInt64, nil }
