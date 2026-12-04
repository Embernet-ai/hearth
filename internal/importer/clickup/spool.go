package clickup

import (
	"fmt"
	"io"
	"os"
)

// Spool reads a download of unknown length onto disk, so the file store, which wants a length, gets one without the
// file ever sitting in memory. The temp file is removed when the returned reader is closed. limit bounds the read.
func Spool(rc io.ReadCloser, limit int64) (io.ReadCloser, int64, error) {
	defer rc.Close()
	f, err := os.CreateTemp("", "clickup-spool-*")
	if err != nil {
		return nil, 0, err
	}
	n, err := io.Copy(f, io.LimitReader(rc, limit+1))
	if err == nil && n > limit {
		err = fmt.Errorf("file exceeds %d bytes", limit)
	}
	if err == nil {
		_, err = f.Seek(0, io.SeekStart)
	}
	if err != nil {
		f.Close()
		os.Remove(f.Name())
		return nil, 0, err
	}
	return &spooled{f}, n, nil
}

type spooled struct{ *os.File }

func (s *spooled) Close() error {
	err := s.File.Close()
	_ = os.Remove(s.File.Name())
	return err
}
