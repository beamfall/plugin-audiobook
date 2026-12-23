//go:build darwin || linux

package audiobook

import (
	"path/filepath"
	"syscall"
	"testing"
)

func TestAudiobookshelfRejectsFIFOWithoutWriter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "export.json")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if f, err := openAudiobookshelfImport(path); err == nil {
		_ = f.Close()
		t.Fatal("accepted a FIFO as an export")
	}
}
