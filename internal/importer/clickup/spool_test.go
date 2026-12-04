package clickup

import (
	"io"
	"os"
	"strings"
	"testing"
)

func TestSpoolHoldsABigDownloadOnDiskAndCleansUp(t *testing.T) {
	body := strings.Repeat("x", 3<<20)
	rc, n, err := Spool(io.NopCloser(strings.NewReader(body)), 8<<20)
	if err != nil || n != int64(len(body)) {
		t.Fatalf("n %d err %v", n, err)
	}
	name := rc.(*spooled).File.Name()
	got, _ := io.ReadAll(rc)
	if string(got) != body {
		t.Fatal("bytes differ")
	}
	rc.Close()
	if _, err := os.Stat(name); err == nil {
		t.Fatal("the spool file was left behind")
	}
	if _, _, err := Spool(io.NopCloser(strings.NewReader(body)), 1<<20); err == nil {
		t.Fatal("a file past the limit was taken")
	}
}
