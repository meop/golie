// Package layout names the entries of a tool's state directory. Every tool
// lays them out the same way, so one tidy cleans any of them, and adds only
// what it alone needs.
//
//	bin/                          the tool and its shims; the one dir on PATH
//	vendor/wedge/                 mallet and its templates; never on PATH
//	extract/<key>/<version>/      one version of one install, unpacked
//	extract/<key>/version         the pointer file shims are stamped through
//	extract/<key>/.<version>.new  a version being unpacked; never there between ops
//	download/<source>/<version>/  the release assets it was unpacked from
//	manifest.json                 what is installed, and what is needed to fetch it again
//	.lock                         one process at a time
//	config.toml                   optional user preferences; each tool defines its keys
//	cache/                        disposable HTTP response cache
package layout

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/meop/golie/vers"
)

// Layout is a state directory rooted at Root.
type Layout struct{ Root string }

func (l Layout) made(elems ...string) (string, error) {
	dir := filepath.Join(append([]string{l.Root}, elems...)...)
	return dir, os.MkdirAll(dir, 0755)
}

// ManifestPath is the manifest file.
func (l Layout) ManifestPath() string { return filepath.Join(l.Root, "manifest.json") }

// LockPath is the file the tool's one-process-at-a-time lock is held on.
func (l Layout) LockPath() string { return filepath.Join(l.Root, ".lock") }

// ConfigPath is the optional file of the user's preferences. It is not
// created, and golie never reads it: each tool defines its keys.
func (l Layout) ConfigPath() string { return filepath.Join(l.Root, "config.toml") }

// CacheDir is where a tool keeps responses it can fetch again, and so can be
// deleted at any time. It is not created.
func (l Layout) CacheDir() string { return filepath.Join(l.Root, "cache") }

// BinDir holds the tool itself and the shims it stamps: everything meant to
// be on the user's PATH. It is created.
func (l Layout) BinDir() (string, error) { return l.made("bin") }

// VendorDir holds the tools the tool needs to work, not the ones it installs
// for you. Nothing here belongs on PATH. It is created.
func (l Layout) VendorDir() (string, error) { return l.made("vendor") }

// ShimDir holds wedge's mallet stamper and its templates. It is created.
func (l Layout) ShimDir() (string, error) { return l.made("vendor", "wedge") }

// ExtractsDir is where installs are unpacked. It is not created: it existing
// says something was installed.
func (l Layout) ExtractsDir() string { return filepath.Join(l.Root, "extract") }

// ExtractPath holds every version of one install, and its version file.
func (l Layout) ExtractPath(key string) string { return filepath.Join(l.ExtractsDir(), key) }

// VersionFilePath is the pointer file naming the version of key installed,
// which shims are stamped through.
func (l Layout) VersionFilePath(key string) string {
	return filepath.Join(l.ExtractPath(key), VersionFile)
}

// VersionFile is the name of an install's pointer file to its version.
const VersionFile = "version"

// VersionPath is where one version of key is unpacked.
func (l Layout) VersionPath(key, version string) string {
	return filepath.Join(l.ExtractPath(key), version)
}

// StagePath is where a version of key is unpacked, for journal.Place.
func (l Layout) StagePath(key, version string) string {
	return filepath.Join(l.ExtractPath(key), "."+version+".new")
}

// DownloadsDir is the cache of release assets. It is not created.
func (l Layout) DownloadsDir() string { return filepath.Join(l.Root, "download") }

// DownloadDir holds the assets of one release of one source. It is created.
func (l Layout) DownloadDir(source, version string) (string, error) {
	dir := filepath.Join(l.DownloadsDir(), SourceToRelPath(source), vers.Normalize(version))
	return dir, os.MkdirAll(dir, 0755)
}

// SourceToRelPath turns a source ("github.com/owner/repo") into a relative
// filesystem path.
func SourceToRelPath(source string) string {
	return strings.ReplaceAll(source, "/", string(filepath.Separator))
}
