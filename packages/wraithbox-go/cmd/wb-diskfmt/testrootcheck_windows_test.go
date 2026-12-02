package main

import "testing"

// TestTestDataDirNoVolume: on Windows a root without a volume, such as
// /scratch/data, or with a volume but no root, such as C:data, is
// relative, so filepath.IsAbs and testDataDir refuse it (S06-05-disks,
// "Test data root").
func TestTestDataDirNoVolume(t *testing.T) {
	for _, root := range []string{`/scratch/data`, `\scratch\data`, `C:data`} {
		requireRefused(t, root)
	}
}
