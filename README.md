<div align="center">

<img src="https://github.com/user-attachments/assets/a0bf7c2e-ce69-42d5-a6ac-12f169972c7e" alt="anpan logo" width="160" />

# anpan

### *Feed a link, bake a file.*

<p>
  <img src="https://img.shields.io/badge/Go-00ADD8?style=for-the-badge&logo=go&logoColor=white" alt="Go" />
  <img src="https://img.shields.io/badge/Bubble_Tea-TUI-e06c9f?style=for-the-badge" alt="Bubble Tea" />
  <img src="https://img.shields.io/badge/aria2-BitTorrent-d4a259?style=for-the-badge" alt="aria2" />
  <img src="https://img.shields.io/badge/yt--dlp-1800%2B_sites-ff0000?style=for-the-badge" alt="yt-dlp" />
  <img src="https://img.shields.io/badge/ffmpeg-audio-007808?style=for-the-badge&logo=ffmpeg&logoColor=white" alt="ffmpeg" />
</p>
<p>
  <a href="https://github.com/KabosuNeko/anpan/releases"><img src="https://img.shields.io/github/v/release/KabosuNeko/anpan?style=flat-square&color=d4a259&label=release" alt="release" /></a>
  <a href="https://github.com/KabosuNeko/anpan/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/KabosuNeko/anpan/ci.yml?style=flat-square&label=ci&color=41cd52" alt="ci" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-5ec8e5?style=flat-square" alt="MIT" /></a>
</p>

A downloader for the terminal: videos, music, torrents, image posts and plain files,<br/>
from one input box. One static binary, no CGo.<br/>
**Paste anything; anpan picks the tool.**

<img src="https://github.com/user-attachments/assets/ac6e4300-7050-4992-b52a-231d63923466" alt="anpan: a YouTube link to formats, a download, then a torrent search" width="100%" />

[Features](#features) - [Install](#install) - [Usage](#usage) - [Keys](#keys) - [Good to know](#good-to-know) - [Docs](#docs)

</div>

## Features

<table>
<tr>
<td width="50%" valign="top">

#### Video and audio
<img src="https://github.com/user-attachments/assets/92238917-007a-414d-a1df-719ed3d9ab76" alt="Formats of a YouTube video" width="100%" />

Any of yt-dlp's 1,800+ sites: every resolution with its size, or audio only as opus, m4a or mp3.

</td>
<td width="50%" valign="top">

#### Direct files
<img src="https://github.com/user-attachments/assets/7365f695-6fe5-4d86-9a77-376f8fcb1c16" alt="A direct download at 26 MB/s" width="100%" />

16 connections per file with aria2c. Google Drive, MediaFire, Pixeldrain and Catbox links resolve to the file.

</td>
</tr>
<tr>
<td width="50%" valign="top">

#### Torrent search
<img src="https://github.com/user-attachments/assets/4d50f619-502f-41a5-9ee0-6903086441e9" alt="Torrent search results" width="100%" />

<kbd>Ctrl</kbd> <kbd>F</kbd>: 7 indexers at once, sorted by seeds, filtered by category and seeders.

</td>
<td width="50%" valign="top">

#### Release details
<img src="https://github.com/user-attachments/assets/20890e81-79b4-4dbc-9d33-724979266feb" alt="Details of one torrent" width="100%" />

<kbd>I</kbd>: size, health, hash and magnet; <kbd>Enter</kbd> downloads, <kbd>Y</kbd> copies the magnet.

</td>
</tr>
<tr>
<td width="50%" valign="top">

#### Seed
<img src="https://github.com/user-attachments/assets/09b63eae-5ec4-42d1-9187-7ee3746fd433" alt="Seeding a folder" width="100%" />

<kbd>Ctrl</kbd> <kbd>E</kbd>: a file or folder becomes a .torrent and a magnet (copied), then seeds.

</td>
<td width="50%" valign="top">

#### Settings
<img src="https://github.com/user-attachments/assets/bdffa060-a344-4a06-84f4-f6bcf7d96be3" alt="Settings" width="100%" />

<kbd>Ctrl</kbd> <kbd>S</kbd>: four tabs (General, Video, Audio, Torrent), saved as you change them.

</td>
</tr>
</table>

- **Links it understands**: magnets, bare info hashes, `.torrent` files and URLs, playlists, Pixiv, Imgur, booru posts,
  Instagram carousels, TikTok photo slides, Kemono and Coomer posts, archive.org items. Multi-file posts list every
  file: take them all or mark some with <kbd>Space</kbd>. Torrents can be opened the same way.
- **Video**: mp4, mkv or webm; AV1, VP9 or H.264; subtitles embedded or beside the file; SponsorBlock; your browser's
  cookies for videos behind a login. Add a range to take a part: `https://youtu.be/... 01:20-03:45`.
- **Music**: tags and cover art embedded, synced `.lrc` lyrics from LRCLIB.
- **Playlists**: the whole list or the one track; a cancel keeps every finished item.
- **Watch a folder**: `anpan watch` downloads each `.torrent`, `.magnet` or link file dropped into it.
- **Batch**: `anpan -i links.txt` takes one link per line.
- **Queue**: press <kbd>A</kbd> or paste while a download runs, and the new links follow it into the same folder.
- **Updates itself**: `anpan update`; yt-dlp is fetched on first use and updated weekly.

## Install

Needs [`aria2c`](https://aria2.github.io/) for torrents and files, and `ffmpeg` for audio and merging.

| | |
|---|---|
| Arch | `sudo pacman -S aria2 ffmpeg` |
| Debian, Ubuntu | `sudo apt install aria2 ffmpeg` |
| macOS | `brew install aria2 ffmpeg` |
| Windows | `winget install aria2.aria2 Gyan.FFmpeg` |

```sh
curl -fsSL https://raw.githubusercontent.com/KabosuNeko/anpan/main/install.sh | bash
```

```powershell
irm https://raw.githubusercontent.com/KabosuNeko/anpan/main/install.ps1 | iex   # Windows
```

```sh
yay -S anpan-git   # Arch (AUR)
```

<details>
<summary><b>From source</b></summary>

Go 1.26.7 or newer:

```sh
git clone https://github.com/KabosuNeko/anpan.git && cd anpan
go build -o anpan . && sudo mv anpan /usr/local/bin/
```

</details>

<details>
<summary><b>Uninstall</b></summary>

```sh
anpan uninstall            # the binary
anpan uninstall --purge    # also ~/.config/anpan and ~/.anpan
```

</details>

## Usage

```sh
anpan                                          # the TUI
anpan "https://youtu.be/aqz-KE-bpKQ"           # a link, magnet, info hash or file
anpan -i links.txt -o ~/Videos                 # every link in a file
anpan search "archlinux" -c all -s seeds       # search torrents (--json for scripts)
anpan seed ~/Music/album                       # make a .torrent and seed it
anpan watch ~/Downloads/watch                  # download what lands in a folder
anpan update                                   # the latest release
```

In the TUI, start the input with `?` to search torrents instead of opening a link.

## Keys

| Key | Action | Key | Action |
|---|---|---|---|
| <kbd>Enter</kbd> | Bake the input | <kbd>Ctrl</kbd> <kbd>F</kbd> | Torrent search |
| <kbd>Tab</kbd> | Paste the clipboard | <kbd>Ctrl</kbd> <kbd>E</kbd> | Seed a file or folder |
| <kbd>↑</kbd> <kbd>↓</kbd> | Input history | <kbd>Ctrl</kbd> <kbd>S</kbd> | Settings |
| <kbd>Esc</kbd> | Cancel, or step back | <kbd>Ctrl</kbd> <kbd>C</kbd> | Quit |
| <kbd>I</kbd> / <kbd>Y</kbd> | Details / copy magnet (search) | <kbd>D</kbd> | Download to another folder (search) |
| <kbd>S</kbd> / <kbd>F</kbd> | Sort / seeder filter (search) | <kbd>[</kbd> <kbd>]</kbd> | Previous / next page (search) |

Every key is in [Configuration](docs/CONFIGURATION.md#1-tui-keybindings-reference).

## Good to know

1. **Settings** live in `~/.config/anpan/config.json`; the managed yt-dlp in `~/.anpan/bin`.
2. **"Download stalled"** on a torrent means no data came for 60 s: no seeders reachable. Try another release.
3. **YouTube asks you to sign in?** Settings > Video > cookies: pick the browser you are logged in with.
4. **Watch folders** keep their history: finished files go to `.processed/`, failed ones to `.failed/` with only
   the links that failed, downloads to `<watch_dir>/done`.

## Docs

- [Supported sites](docs/SUPPORTED_SITES.md): every site, indexer and how each is read.
- [Configuration](docs/CONFIGURATION.md): settings, config keys, all keys, launcher and window manager setup.
- [Troubleshooting](docs/TROUBLESHOOTING.md): yt-dlp, aria2c, ffmpeg, cookies, torrent networking.

## License

[MIT](LICENSE)
