package running

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// asking leaves the file where it was
func TestHeldNotForAFileNothingRunsFrom(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tool.exe")
	if err := os.WriteFile(path, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if Held(path) {
		t.Error("held, though nothing runs from it")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("asking took the file: %v", err)
	}
}

// windows holds it even set aside under another name; nothing else does
func TestHeldTheRunningProgramsFile(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	aside := filepath.Join(filepath.Dir(self), "."+filepath.Base(self)+".1.old")
	if err := os.Rename(self, aside); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Rename(aside, self) })
	if got, want := Held(aside), runtime.GOOS == "windows"; got != want {
		t.Errorf("Held(the running program, set aside) = %v, want %v", got, want)
	}
	if _, err := os.Stat(aside); err != nil {
		t.Fatalf("asking took the file: %v", err)
	}
}
