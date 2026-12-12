// Package home resolves the user's home directory for a tool that keeps its
// state under it, with a guard that keeps that tool's tests out of the real
// one.
package home

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Dir returns the user's home, or the one the environment variable testEnv
// names. A test binary never falls back to the real home, so a missed setup
// fails before it can modify what is installed.
func Dir(testEnv string) (string, error) {
	if dir := os.Getenv(testEnv); dir != "" {
		return filepath.Clean(dir), nil
	}
	if runningUnderGoTest() {
		return "", fmt.Errorf("refusing to use the real user home during tests: set %s", testEnv)
	}
	return os.UserHomeDir()
}

// UsingTest reports whether Dir is redirected by testEnv, so OS-specific
// paths such as LOCALAPPDATA can be kept under the same root.
func UsingTest(testEnv string) bool {
	return os.Getenv(testEnv) != ""
}

func runningUnderGoTest() bool {
	if flag.Lookup("test.v") != nil {
		return true
	}
	name := strings.ToLower(filepath.Base(os.Args[0]))
	return strings.HasSuffix(name, ".test") || strings.HasSuffix(name, ".test.exe")
}
