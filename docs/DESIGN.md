# golie design

golie is the library gitbin and goup are built on: the parts of a tool that installs other tools, and keeps itself and
its own helpers current. This file holds what the code does not say: the guarantees the packages keep together, how an
install and a refresh run, why they are shaped as they are, and what was tried and dropped.

## Purpose and scope

gitbin installs many packages from GitHub and GitLab releases. goup installs Go toolchains, and is the same tool with
one package, `go`. Both write the same state directory, so one library holds everything that touches it, and one `tidy`
cleans either. A change here changes both tools.

The library is the backend. What a tool says, asks and names its commands stays in the tool. `manifest`, `layout`,
`journal` and `tidy` never print or prompt. `ui` and `doctor` are the exceptions that exist to give both tools the same
words and the same blank lines, and they never decide what a tool says.

A package takes the paths and names it needs as arguments. Nothing here knows a tool's name or where its state lives,
nor what a package is: goup's only one is `go`, and it passes that where gitbin passes a name.

Matching and ordering of versions are each tool's own: gitbin's semver rules, goup's go.dev names. What goup takes from
golie and what stays its own is in [goup's design](https://github.com/meop/goup/blob/main/docs/DESIGN.md). `vers` holds
only what `manifest` keys and `layout` download dirs are built on.

## Invariants

- The manifest is the commit point. An entry is written only once a package's whole op succeeded, and anything short of
  that rolls the journal back, so the manifest an interrupted op leaves still describes the state directory.
- Nothing fetched is used before it is checked. A download is hashed as it is written and a mismatch is removed. An
  archive is checked against its release's `SHA256SUMS`, and that against `SHA256SUMS.sig` where the release is signed.
  The meop release key is built into `sig`, never fetched.
- Nothing goes online unasked. A vendored tool is fetched where it is missing, and otherwise moves only when the user
  runs the tool's `refresh`.
- Nothing is pinned. A vendored tool and a tool's own upgrade take the latest release.
- No GitHub API and no `gh`. Which release is newest is read from where a release page's `latest` redirects, and every
  fetch is a plain https download.
- A version a running program was started from is never removed.
- A shim is replaced or removed only if it is the tool's own: its wedge trailer names a target under `Owned`.
- The manifest's JSON field names are a contract. Changing one changes every state directory in use, and `Load` reads no
  old name.
- Extraction fails on an entry that would leave the destination or is not a plain file or directory.
- No file or directory at the module root may differ from another only by case. Go refuses a module that has one.

## Flows

### An install

A tool unpacks a version into a stage in the install's directory, then drives the `journal`: `Place` moves the stage to
`extract/<key>/<version>` (beside a version already there rather than over it), `Point` moves the `version` file to name
it, and shims are stamped through that file. Each mutation is recorded with its undo before it is made. The tool then
writes the manifest, which is the commit. Only after it does the version `Point` moved the file off get removed, because
every undo restores from it, and `tidy.PruneInstall` clears the install's other versions, returning what a running
program kept for `tidy` to retry. Short of the manifest write the journal rolls back newest first. Rollback never stops
at an undo that fails: the step that resists undoing is typically what failed the op, and stopping would strand the
steps before it.

### Vendored tools

`vendored.Ensure` installs the latest release only where the directory holds none, and otherwise asks nothing of the
network. `Refresh` is the one call that looks for a newer release, for a command the user runs to mean that. Either
installs only what passed its checks: the archive against the release's manifest, the manifest against its signature
when the tool names a key. It leaves the directory holding the release's files, `.version` written last, and nothing
else beside what `Options.Keep` names. `Label` and `Said` word a vendored tool and a refresh's outcome once, so every
tool prints the same words.

wedge is the one vendored tool golie knows (`wedge.Release`). A new wedge release needs nothing here: a tool's `refresh`
takes it. A new platform, or a change to how wedge names its archives or what is in them, is a change to
`wedge.Release`.

### A tool's own upgrade

`upgrade.Self` reads the newest release from where `releases/latest` redirects, checks the archive against `SHA256SUMS`
(and that against its signature when a `Key` is named), and replaces the running binary. A tool that names `Dir`, where
its installer puts it, upgrades only the copy there. `Check` refuses any other copy before anything is fetched, as a
`NotSelfInstalledError` the tool words itself.

### tidy

`tidy.Find` lists what the manifest does not account for (shims, extract dirs, cached downloads, host entries) and what
it claims that is gone (broken installs). The tool shows the result and asks; `tidy` prints nothing and asks nothing.
Nothing it removes can be rolled back, so the order is the safety: a file that will not delete keeps its manifest entry.
Inside an install it keeps the `version` file and the version it names. A version a running program was started from is
not listed until the program has stopped, and nor is a shim a program runs from (`running.Held`).

### Line spacing

`ui` is where every tool gets its blank lines. `Break` asks for one, deferred, so a run never starts or ends on one and
two never stack. `Prompt`, `Menu`, `Confirm` and `Table` ask for their own before them and none after, so a menu shown
again inside one prompt gets its blank too. With `SetAssumeYes`, `Confirm` asks for the confirm's blank itself, since
`-y` answers a prompt without showing it and the blank still comes. `StepEnd`, called as a per-item loop moves on, asks
for one only when a prompt (not a confirm) was answered since the last call, so the next item does not run on under the
answer's output. Nothing in golie prints a blank outside `ui`.

### Run-wide presentation

The state a tool's flags set once is held in `ui`, each with a `Set...`: assume-yes (`Confirm` answers itself), preview
(`Gate` shows its table and stops, `PreviewStop` is the stop for a step without a table) and names-only (`Out`, `Warn`
and `Pass` go silent, `Names` is all that prints, `Fail` still does). `Failures` is the closing table of what failed and
why, in the order the user typed the names or else by name. The dry-run line is worded here once. `doctor` does the same
for a doctor command: the title and rule, a `[PASS]`/`[WARN]`/`[FAIL]` line a check, and `Present`, `Vendored` and
`Size` for what a tool finds, so a tool's own checks never print a line of their own shape.

## Decisions

### The version file is a regular file naming a directory

An install is `extract/<key>/<version>`, and shims are stamped through `extract/<key>/version`, which names the version
dir relative to itself. Shims stay the same files from one version to the next, and moving the pointer works while a
program runs from the version it points at. The history shows the path there:

- Before 0.5.0 a shim pointed into the versioned dir, so every upgrade changed the shim's target.
- 0.5.0 gave the install one path, `extract/<key>`, and swapped a staged dir into it. That renames the dir a running
  program runs from, which Windows does not allow.
- 0.6.0 went back to version dirs and a `latest` link: an absolute symlink on unix, a junction on Windows.
- 0.7.0 replaced the link with a file. A symlink or junction a user makes is hidden from an elevated process on Windows,
  which an administrator's ssh login is; a file reads the same to every process on every platform. The `link` package
  went away and `pointer` took its place.
- 0.7.2 named the file `version` rather than `latest`, since it holds a version dir's name and `latest` is what an
  unpinned install's pin level is called.

`tidy` and `PruneInstall` keep the entry that is the version file as a file, and `journal.Point`'s undo puts back
whatever file was there. Both exist because on a filesystem that folds case (macOS, Windows) the file can sit under the
name an older layout left, as Go's `VERSION`. 0.12.1 dropped the case-folded match once no host had that layout.

### Nothing is pinned

Through 0.8 a vendored helper was pinned in the build to a version and the sha256 of its archive and of each file kept,
and the files were re-checked by content every time they were about to be used (cheaper than spawning the helper to ask
its version, and it catches a copy damaged or swapped). 0.9.0 dropped the pins, `pinned` and `cmd/pin`. A vendored tool
and a tool's own upgrade take the latest release, so a fix in one reaches the others without a golie release. What a pin
guaranteed now comes from the release: its archive must match the checksum manifest, and that its signature, where the
release is signed.

### No GitHub API

The API is rate limited and wants a token. Reading where `releases/latest` redirects needs neither, and a download is a
URL built from the tag. This holds for `upgrade` and `vendored` alike.

### Which copy a tool upgrades

`upgrade.Self.Dir` exists because a copy put somewhere else was put there by a package manager, `go install` or a build,
and replacing it in place would leave that describing a binary it did not install. A `Self` with no `Dir` upgrades
wherever it runs.

### Keeping a running program's binary

`running` finds programs by the path each was started from: `/proc` on Linux, `kern.procargs2` on macOS, a process
snapshot on Windows. The reasons are two. A long-running server outlives the upgrade that replaced it, and macOS's
firewall drops connections to a program it can no longer read; the upgrade of one such server removed the binary it ran
from. And Windows will not delete a running program's file, so a removal that reached it stopped halfway.

`running.Held` asks the file itself on Windows (marked for deletion, then unmarked again) because Windows names a
process by the path it started from, and a shim that was set aside by a stamp is no longer at that path. `running.Under`
resolves links on both sides, as macOS's temp dir and Windows' short names need.

### Shims are recognised by wedge's trailer

`shim.StampedTarget` reads the trailer wedge writes, and wants the stamped target under `Owned`. The trailer is wedge's
format, never a string in golie's code. Before wedge 0.3.0 the shim was recognised by an error message's text anywhere
in the file, so a reworded message lost a tool every shim it had, and a target in a sibling of `Owned` passed. On macOS
wedge 0.6.0 moved the trailer inside the code signature, so it is read from right before the signature.

`Stamper` does not delete a running shim first: Windows refuses, and mallet moves the old shim aside itself.

A pinned install's shim is named for its key, such as `mise@2026.4.11`. wedge runs a shim whose name differs from its
target under the target's path, because a tool that took itself for a shim of that name found the shim on PATH and ran
it again until the process limit.

### No restamp call

`Stamper.Restamp`, a call that stamped a shim again when the wedge vendored now had not stamped it, was added in 0.8.0
and reverted in 0.8.1 as unused. A tool's reinstall stamps its shims again.

### A confirm with nobody to answer is no

An EOF used to read as an empty answer, and empty is yes, so a script with no terminal confirmed on its own behalf,
`--non-interactive` included. Now `Confirm` says why and answers no; `--yes` is how a script says yes. The prompt shows
`[[y]/n]`, the brackets marking what an empty answer picks.

### `vers` is small on purpose

0.12.0 removed `Constraint.Matches`, `CompareVersions`, `IsVersionToken` and the `NormalizeVersion` alias. They had come
with gitbin's matching, which does not serve goup's go.dev names. `SplitJunk`, `Normalize` and `ParseConstraint` stayed
for manifest keys and download dirs.

### The `vers` package name

0.1.0 shipped a `version` package beside the `VERSION` file at the module root, and `go get` refused the module with a
file name collision. The package became `vers` in 0.1.1.

### Manifest shape

The manifest has `source` (package name to source: a host and a path with no scheme), `extract` (key to pin level,
version, assets, and the shim to binary and font maps) and `host` (host to what the tool recorded about it, today only
`provider`, an opaque string golie never reads; left out of the file while empty). A host is a source's first path
component, and one no source is on is dropped, by `RemoveExtract` as it drops a source and by `tidy`. A key is the
package name, or `name@pin` for a pinned install, and the pin level (`14`, `14.1`, `14.1.0`) is how much of a version an
install is held to. An entry records its release's tag as the repo spells it (0.11.3).

### Layout

Every tool lays its state out the same way, so one `tidy` cleans any of them. `layout`'s package comment is the table of
entries. A tool adds only what it alone needs (gitbin: `registry/<source>/*.toml`, `token/<host>`).

## Limits

- macOS x86_64 is no longer built or tested. CI covers Linux and Windows on x86_64 and arm64, and macOS on arm64.
- Where names fold case (macOS, Windows), a test cannot make two names that differ only by case.
- A release that is not signed is checked against its checksum manifest only.

## Where it is headed

No plan is recorded in the history or the notes.
