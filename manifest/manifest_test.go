package manifest

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLoadStartsEmpty(t *testing.T) {
	m, err := Load(filepath.Join(t.TempDir(), "manifest.json"))
	if err != nil || m.Sources == nil || m.Hosts == nil || m.Extracts == nil || len(m.Extracts) != 0 {
		t.Fatalf("fresh manifest = %+v, %v", m, err)
	}
}

// the file is the contract two tools share, so its field names are pinned here
func TestSaveWritesTheContract(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	path := filepath.Join(dir, "manifest.json")
	m := New()
	m.Sources["go"] = "go.dev/dl"
	m.Extracts["go@1.26"] = Entry{Pin: PinMinor, Version: "1.26.9", Tag: "go1.26.9", Assets: []string{"a.tar.gz"}, Bin: map[string]string{"go@1.26": "bin/go"}}
	if err := Save(m, path); err != nil {
		t.Fatal(err)
	}
	want := `{
  "source": {
    "go": "go.dev/dl"
  },
  "extract": {
    "go@1.26": {
      "pin": "minor",
      "version": "1.26.9",
      "tag": "go1.26.9",
      "assets": [
        "a.tar.gz"
      ],
      "bin": {
        "go@1.26": "bin/go"
      }
    }
  }
}
`
	if got, _ := os.ReadFile(path); string(got) != want {
		t.Errorf("saved\n%s\nwant\n%s", got, want)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("a save left %d files beside the manifest", len(entries)-1)
	}
	back, err := Load(path)
	if err != nil || back.Extracts["go@1.26"].Bin["go@1.26"] != "bin/go" || back.Extracts["go@1.26"].Tag != "go1.26.9" {
		t.Errorf("loaded %+v, %v", back, err)
	}
}

// a host is in the file only while the manifest holds one
func TestHostsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manifest.json")
	m := New()
	m.Sources["foo"] = "git.example.org/team/foo"
	m.Extracts["foo"] = Entry{Pin: PinLatest, Version: "1.0.0"}
	m.Hosts["git.example.org"] = Host{Provider: "gitlab"}
	if err := Save(m, path); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), `"host": {
    "git.example.org": {
      "provider": "gitlab"
    }
  }`) {
		t.Errorf("saved without the host:\n%s", data)
	}
	back, err := Load(path)
	if err != nil || back.Hosts["git.example.org"].Provider != "gitlab" || back.Sources["foo"] != "git.example.org/team/foo" {
		t.Errorf("loaded %+v, %v", back, err)
	}

	empty := filepath.Join(t.TempDir(), "manifest.json")
	if err := Save(New(), empty); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(empty); strings.Contains(string(data), "host") {
		t.Errorf("an empty host map was saved:\n%s", data)
	}
	if err := os.WriteFile(empty, []byte(`{"source":{"a":"github.com/a/b"}}`), 0644); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(empty); err != nil || got.Hosts == nil || got.Extracts == nil {
		t.Errorf("a file without host or extract loaded as %+v, %v", got, err)
	}
}

// the old key is not read: no migration lives here
func TestLoadIgnoresTheRepoKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manifest.json")
	if err := os.WriteFile(path, []byte(`{"repo":{"a":"github.com/a/b"}}`), 0644); err != nil {
		t.Fatal(err)
	}
	if m, err := Load(path); err != nil || len(m.Sources) != 0 {
		t.Errorf("loaded %+v, %v", m, err)
	}
}

func TestHostOf(t *testing.T) {
	for source, want := range map[string]string{
		"github.com/a/b":            "github.com",
		"gitlab.com/group/sub/proj": "gitlab.com",
		"go.dev/dl":                 "go.dev",
		"git.example.org":           "git.example.org",
		"":                          "",
	} {
		if got := HostOf(source); got != want {
			t.Errorf("HostOf(%q) = %q, want %q", source, got, want)
		}
	}
}

// a host is forgotten with the last source on it, not the first
func TestRemoveExtractDropsAnUnusedHost(t *testing.T) {
	m := New()
	m.Sources["fzf"] = "github.com/junegunn/fzf"
	m.Sources["bat"] = "github.com/sharkdp/bat"
	m.Sources["foo"] = "git.example.org/team/foo"
	for name := range m.Sources {
		m.Extracts[name] = Entry{}
	}
	m.Hosts["github.com"] = Host{Provider: "github"}
	m.Hosts["git.example.org"] = Host{Provider: "gitlab"}

	m.RemoveExtract("foo")
	if _, ok := m.Hosts["git.example.org"]; ok {
		t.Error("the host stayed after its last source went")
	}
	m.RemoveExtract("fzf")
	if _, ok := m.Hosts["github.com"]; !ok {
		t.Error("the host went while bat was still on it")
	}
	m.RemoveExtract("bat")
	if len(m.Hosts) != 0 {
		t.Errorf("left %+v", m.Hosts)
	}
}

func TestPruneHosts(t *testing.T) {
	m := New()
	m.Sources["fzf"] = "github.com/junegunn/fzf"
	m.Hosts["github.com"] = Host{Provider: "github"}
	m.Hosts["b.example"] = Host{}
	m.Hosts["a.example"] = Host{}
	if got := m.OrphanHosts(); !slices.Equal(got, []string{"a.example", "b.example"}) || len(m.Hosts) != 3 {
		t.Errorf("OrphanHosts = %v, left %+v", got, m.Hosts)
	}
	if got := m.PruneHosts(); !slices.Equal(got, []string{"a.example", "b.example"}) {
		t.Errorf("PruneHosts = %v", got)
	}
	if _, ok := m.Hosts["github.com"]; !ok || len(m.Hosts) != 1 {
		t.Errorf("left %+v", m.Hosts)
	}
	if got := m.PruneHosts(); len(got) != 0 {
		t.Errorf("a second prune dropped %v", got)
	}
}

func TestLoadRejectsWhatIsNotAManifest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manifest.json")
	if err := os.WriteFile(path, []byte("{"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("a truncated manifest loaded")
	}
}

// a package's source is forgotten with its last install, not its first
func TestRemoveExtract(t *testing.T) {
	m := New()
	m.Sources["fzf"] = "github.com/junegunn/fzf"
	m.Extracts["fzf"] = Entry{}
	m.Extracts["fzf@0.70"] = Entry{}
	m.RemoveExtract("fzf")
	if _, ok := m.Sources["fzf"]; !ok {
		t.Fatal("the source went while fzf@0.70 was still installed")
	}
	m.RemoveExtract("fzf@0.70")
	if len(m.Sources) != 0 || len(m.Extracts) != 0 {
		t.Fatalf("left %+v", m)
	}
}

func TestFindBySourceAndKeys(t *testing.T) {
	m := New()
	m.Sources["rg"] = "github.com/BurntSushi/ripgrep"
	m.Extracts["rg"] = Entry{}
	m.Extracts["fzf@14"] = Entry{}
	if name, ok := m.FindBySource("github.com/BurntSushi/ripgrep"); !ok || name != "rg" {
		t.Errorf("FindBySource = %q, %v", name, ok)
	}
	if _, ok := m.FindBySource("github.com/nobody/nothing"); ok {
		t.Error("found a source nothing is registered with")
	}
	if got := m.Keys(); !slices.Equal(got, []string{"fzf@14", "rg"}) {
		t.Errorf("Keys = %v", got)
	}
}

func TestDiscovered(t *testing.T) {
	e := Entry{Bin: map[string]string{"a": "bin/a"}, BinDeclined: []string{"bin/b"}, Font: map[string]string{"f": "f.ttf"}, FontDeclined: []string{"g.ttf"}}
	if got := e.DiscoveredBins(); !slices.Equal(got, []string{"bin/a", "bin/b"}) {
		t.Errorf("DiscoveredBins = %v", got)
	}
	if got := e.DiscoveredFonts(); !slices.Equal(got, []string{"f.ttf", "g.ttf"}) {
		t.Errorf("DiscoveredFonts = %v", got)
	}
}

func TestKeys(t *testing.T) {
	for _, tc := range []struct {
		name, version, key, pin string
	}{
		{"fzf", "", "fzf", PinLatest},
		{"fzf", "14", "fzf@14", PinMajor},
		{"fzf", "v14.1", "fzf@14.1", PinMinor},
		{"go", "1.26.4", "go@1.26.4", PinFixed},
		// a pin that is not numbers all the way names one release
		{"go", "1.28rc1", "go@1.28rc1", PinFixed},
	} {
		key := Key(tc.name, tc.version)
		if key != tc.key {
			t.Errorf("Key(%q, %q) = %q, want %q", tc.name, tc.version, key, tc.key)
		}
		if got := Pin(tc.version); got != tc.pin {
			t.Errorf("Pin(%q) = %q, want %q", tc.version, got, tc.pin)
		}
		name, version, pinned := ParseKey(key)
		if name != tc.name || pinned != (tc.version != "") || (pinned && "v"+version != tc.version && version != tc.version) {
			t.Errorf("ParseKey(%q) = %q, %q, %v", key, name, version, pinned)
		}
	}
}

func TestShimNameAndBinPath(t *testing.T) {
	for _, tc := range []struct{ key, bin, want string }{
		{"go", "go", "go"},
		{"go", "go.exe", "go.exe"},
		{"go@1.26", "gofmt", "gofmt@1.26"},
		{"go@1.26", "gofmt.exe", "gofmt@1.26.exe"},
	} {
		if got := ShimName(tc.key, tc.bin); got != tc.want {
			t.Errorf("ShimName(%q, %q) = %q, want %q", tc.key, tc.bin, got, tc.want)
		}
	}
	if dir, name := ParseBinPath("bin/go"); dir != "bin" || name != "go" {
		t.Errorf("ParseBinPath(bin/go) = %q, %q", dir, name)
	}
	if dir, name := ParseBinPath("fzf"); dir != "" || name != "fzf" {
		t.Errorf("ParseBinPath(fzf) = %q, %q", dir, name)
	}
}
