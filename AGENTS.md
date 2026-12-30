# anpan — project instructions

Pure Go terminal downloader: Bubble Tea TUI, torrent search and seeding, media extraction via yt-dlp/aria2c. Module `github.com/KabosuNeko/anpan`, Go 1.26.

## Commands

- Build: `go build ./...` (binary: `go build -o anpan .`)
- Test: `go test -count=1 ./...` (includes live network tests; `-short` skips them, as CI does)
- Golden files (`testdata/*.txt` in core, engine and tui) hold recorded behaviour. After an intended change: `go test ./internal/<package> -run Golden -update`, then read the diff
- Format: `gofmt -w .`, then `gofmt -l .` must be empty
- Vet/lint: `go vet ./...` and `go run honnef.co/go/tools/cmd/staticcheck@latest ./...`

## Layout

- `cmd/` — cobra commands (root, search, seed, watch, update, uninstall)
- `internal/core/` — target router: classifies input into torrent, search, seed, video, archive, or direct
- `internal/engine/` — extractors and download backends (yt-dlp, aria2c, site scrapers, torrent create/search)
- `internal/system/` — config JSON, history, update check, notifications, clipboard
- `internal/tui/` — Bubble Tea model (`app.go` only dispatches), one file per screen
- `internal/units/` — byte/duration/path formatting

## Constraints

- Keep `install.sh`, `install.ps1`, and `.goreleaser.yaml` consistent: release assets are version-less (`anpan-<os>-<arch>`), archives must contain `assets/*` and `LICENSE`.
- `~/.config/anpan/config.json` is user-facing; do not rename keys or change defaults without a migration path.
- URLs, magnets, titles and file names from users or sites are untrusted: they must never become an option of a child process. Pass them after `--`, and reject line breaks in aria2c input files.
- Emoji in CLI/TUI output is intentional.
- Comments: godoc on exported symbols and non-obvious intent only; no narrative step comments.
- `main` must stay green: build, vet, and full tests before reporting done.
- Ask before deleting a public file, changing a CLI flag, or altering the config schema.

## Decisions

Intended behaviour that can look like a bug. If you change one, update this section in the same commit.

- Batch exit codes: 0 when every item is done, 1 when any item failed or is incomplete, 130 when stopped before the end, even if items had already failed. Scripts must be able to tell a stop from a failure.
- A direct link that returns an HTML page is an error and the page is deleted, also for `.php` links: it is nearly always a login or expired-link page. The content decides, because servers get the Content-Type wrong. Links to `.html` and text sources (`wantsHTML`) are exempt, and multi-file posts are not checked.
- Choosing files in a torrent can leave part of a neighbouring file on disk, because pieces cross file borders. Do not add `--bt-remove-unselected-file`: it would also delete files of an earlier download.
- Ctrl+C and signals must also stop aria2c and yt-dlp. They get SIGINT and 5 s before a kill, so that aria2c can save its progress. Bubble Tea does not tell the model about a signal, so call `Model.Stop` after every run.
- Seeding writes `name (2).torrent` when `name.torrent` was not made by anpan: the user may have no other copy of it.
- Save `config.json` and `history.json` only through `writeFile` in `internal/system`: a crash must not damage them, and symlinks, owner and permissions are kept. It writes in place only where the file cannot be replaced.
- Text from sites, torrents and child processes can carry terminal escape codes. Print it with `printf` in `cmd/`, one of the `style*` styles in `internal/tui/`, or `units.Printable`, never with plain `fmt`.
- `v1.1.1-3-gd94385f` (git describe) counts as 1.1.1; a version without a number (`dev`) is older than every release.
- `anpan update` never replaces a copy owned by pacman, it only explains how to update. Ask pacman only when there is an update, not while drawing.
- Not done on purpose: `anpan watch` does not seed torrents (one would block its job slot), the queue is lost on quit, and public trackers are added to magnets only, as they would leak a private `.torrent`.
