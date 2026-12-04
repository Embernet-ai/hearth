package files

import (
	"errors"
	"testing"
)

// A 950 MB site video was refused at the old 512 MiB cap. It goes through now, and a file past the new limit still does not.
func TestCheckSizeTakesALargeVideoAndRefusesPastTheLimit(t *testing.T) {
	if err := checkSize(950_755_694); err != nil {
		t.Fatalf("a 950 MB file was refused: %v", err)
	}
	if err := checkSize(MaxUploadBytes); err != nil {
		t.Fatalf("a file at the limit was refused: %v", err)
	}
	if err := checkSize(MaxUploadBytes + 1); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("a file past the limit was taken: %v", err)
	}
	if err := checkSize(-1); err == nil {
		t.Fatal("a negative size was taken")
	}
}
