# AGENTS.md

golie is the library gitbin and goup share. A change here changes both, so a package's behavior is documented where it
lives and tested here, not in either tool. `docs/DESIGN.md` holds the guarantees, flows and decisions the code does not
show.

## After every code change

```sh
go build ./...
go test ./...
gofmt -w .
dprint fmt
golangci-lint run ./...
```

CI uses `ubuntu-latest`, `macos-latest` and `windows-latest` for the native x64/Apple Silicon jobs. Linux ARM64 uses
`ubuntu-26.04-arm`, and Windows ARM64 uses `windows-11-arm`, because these architectures have no standard floating
latest label. These jobs test the shared library; the consuming applications set their release linkage and runtime
baselines. CI runs the tests on Linux and Windows on x86_64 and arm64, and macOS on arm64; the dev skill covers running
them on another os.

## Publishing

Bump the version in `VERSION` and push to `main`. The pipeline (`.github/workflows/pipeline.yaml`) skips the rest if
`v<VERSION>` already exists, then validates (fmt) and tests on every platform and architecture gitbin and goup ship for,
then creates a GPG-signed tag `v<VERSION>`. The tag is the release: a Go module needs nothing else. A prerelease version
publishes from an `rc-` branch. A tool picks a release up with `go get github.com/meop/golie@v<VERSION>`.

## Where the code misleads

- A package takes the paths and names it needs as arguments. Nothing here knows a tool's name or where its state lives,
  nor what a package is.
- The backend is here and the conversation is not. What a tool prints, asks and names its commands stays in the tool;
  `manifest`, `layout`, `journal` and `tidy` never print or prompt. Only `ui` and `doctor` print, and a tool prints what
  they give it rather than its own wording.
- No file or directory at the module root may differ from another only by case. Go refuses a module that has one, which
  is why the version package is `vers`.
- The `manifest` JSON field names are a contract: a change to one breaks every state directory in use.
- A shim is recognised by wedge's trailer, wedge's own format. Never match a string from golie's code.
- Nothing is pinned, and nothing goes online unasked. No GitHub API and no `gh`; the newest release is read from where
  `releases/latest` redirects.
- `vers` does no matching or ordering. gitbin orders by semver and goup by go.dev's names, each its own.
- A version a running program was started from is never removed, by an install's prune or by `tidy`.
- A new wedge release needs nothing here: a tool's `refresh` takes it. A new platform, or a change to how wedge names
  its archives or what is in them, is a change to `wedge.Release`.

## Line spacing

`ui` is where every tool gets its blank lines, and nothing in golie prints a blank outside it. `ui` never decides what a
tool says. Read docs/DESIGN.md, Line spacing, before changing `Break`, `Prompt`, `Menu`, `Confirm`, `Table` or
`StepEnd`.

## Read docs/DESIGN.md before changing

- an install's steps, `journal`, `pointer`, or the `version` file: Flows (An install), Decisions (The version file)
- `vendored`, `upgrade`, `sig` or what a release is checked against: Invariants, Flows, Decisions (Nothing is pinned)
- `tidy` or `running`: Flows (tidy), Decisions (Keeping a running program's binary)
- `shim` or `wedge`: Decisions (Shims are recognised by wedge's trailer)
- `manifest` or `layout`: Decisions (Manifest shape, Layout)
- `ui` or `doctor`: Flows (Line spacing, Run-wide presentation)
