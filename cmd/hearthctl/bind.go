package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

// runBind writes one small file into the backup volume and removes it. The chart runs it before an upgrade so the backup volume
// has a pod that uses it: on a storage class that waits for its first consumer (k3s local-path), the volume stays Pending
// until the first nightly backup, and `helm upgrade --wait` reads a Pending volume as a release that is not ready and marks
// the release failed, every time, for the first day of an install. It also proves the volume is writable by the backup's user.
func runBind(_ context.Context, args []string) error {
	fs := flag.NewFlagSet("bind", flag.ExitOnError)
	dir := fs.String("dir", "", "the backup volume's mount path")
	_ = fs.Parse(args)
	if *dir == "" {
		return errors.New("bind needs -dir")
	}
	f, err := os.CreateTemp(*dir, ".hearth-bind-")
	if err != nil {
		return fmt.Errorf("the backup volume is not writable: %w", err)
	}
	name := f.Name()
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Remove(name); err != nil {
		return err
	}
	fmt.Println("the backup volume is bound and writable:", filepath.Clean(*dir))
	return nil
}
