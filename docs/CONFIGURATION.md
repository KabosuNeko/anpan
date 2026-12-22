# Configuration & Keybindings

`anpan` can be configured interactively through its tabbed settings modal (`Ctrl+S`) or by editing the JSON configuration file directly.

---

## 1. TUI Keybindings Reference

### Global Shortcuts
| Key | Context | Action |
| :--- | :--- | :--- |
| `Ctrl + S` | Main screen / result screen | Open tabbed settings modal |
| `Ctrl + C` | Anywhere | Quit and cancel the running download |
| `Esc` | Modals & Menus | Close modal, cancel prompt, or step back |

---

### Main Screen (`StageInput`)
| Key | Action |
| :--- | :--- |
| `Enter` (`↵`) | Bake input (Inspect URL, magnet, InfoHash, or search query) |
| `Ctrl + F` (`^f`) | Open Torrent Search & Browse interface |
| `Ctrl + E` (`^e`) | Open Torrent Creation & Seeding prompt |
| `Ctrl + S` (`^s`) | Open Settings modal |
| `Tab` | Paste URL / target from clipboard into input box |
| `↑` / `↓` or `Ctrl+K` / `Ctrl+J` | Recall previous target input history |

---

### Torrent Search & Browse (`StageSearch`)
The torrent search interface utilizes 100% of the terminal viewport with responsive 2-column layout:

| Key | Context | Action |
| :--- | :--- | :--- |
| `↑` / `↓` or `Ctrl+K` / `Ctrl+J` | Results / Sidebar | Move item cursor |
| `←` / `→` (`h` / `l`) | Any | Switch focus between Sidebar, Search input, and Results |
| `Tab` / `Shift + Tab` | Any | Cycle focus between UI regions |
| `/` | Any | Instantly focus search input field (a magnet or info hash entered there is opened) |
| `Enter` (`↵`) or `d` | Results | Download selected torrent using default settings |
| `D` (Shift + D) | Results | Choose custom destination folder before downloading |
| `c` | Results | List the files of the torrent and choose which to download |
| `i` or `Space` | Results | Toggle full Inspector detail view for the selected release |
| `y` | Results | Copy magnet link of selected release to system clipboard |
| `s` | Results | Cycle sort mode: `seeds ↓` → `size ↓` → `size ↑` → `peers ↓` → `name A–Z` → `source A–Z` |
| `f` | Results | Cycle minimum seeder filter: `All` → `1+` → `5+` → `20+` seeds |
| `[` / `]` or `<` / `>` | Results | Navigate to Previous / Next page |
| `p` / `n` | Results | Navigate to Previous / Next page |
| `PgDn` / `PgUp` | Results | Jump cursor down / up by 10 items |
| `Ctrl + D` / `Ctrl + U` | Results | Jump cursor down / up by 10 items |
| `Home` / `End` | Results | Jump to the very first / last item in the list |
| `Esc` | Any | Return to main Anpan screen |

---

### Torrent Detail Inspector Modal
Opened with `i` or `Space` on any search result:

| Key | Action |
| :--- | :--- |
| `Enter` (`↵`) or `d` | Download this release |
| `D` (Shift + D) | Pick custom destination folder for this download |
| `y` | Copy full magnet URI to clipboard |
| `Esc` or `i` | Close inspector and return to search results table |

---

### Format and File List (`StageSelecting`)
| Key | Action |
| :--- | :--- |
| `↑` / `↓` | Move the cursor |
| `PgUp` / `PgDn`, `Home` / `End` | Jump by 10 rows, or to the first / last row |
| `Space` | Mark a file; `Enter` then downloads all marked files (file lists only) |
| `Enter` (`↵`) | Download the marked files, or the row under the cursor |
| `Esc` | Go back |

---

### Running Download (`StageBaking`)
| Key | Action |
| :--- | :--- |
| `a`, or paste | Add links to the queue (several at once, separated by spaces or lines) |
| `Esc` | Cancel this download, or stop seeding; the next link in the queue starts |

Queued links run one after another into the folder of the first download, in the `preferQuality` of the settings (`ask` means the best). The queue is gone when anpan quits.

---

### Destination Folder Picker (`StageDest`)
| Key | Action |
| :--- | :--- |
| `↑` / `↓` | Navigate preset destination options |
| `o` | Focus text box to edit custom directory path |
| `Enter` (`↵`) | Confirm selected destination and start download |
| `Esc` | Cancel and return to previous screen |

---

### Tabbed Settings Modal (`StageSettings`)
Press `Ctrl+S` from the main screen or result screen to open the 4-tab compact configuration interface:

| Key | Action |
| :--- | :--- |
| `Tab` / `Shift + Tab` | Switch to Next / Previous Settings Tab |
| `[` / `]` | Switch to Previous / Next Settings Tab |
| `1`, `2`, `3`, `4` | Jump directly to Tab 1 (`General`), 2 (`Video`), 3 (`Audio`), or 4 (`Torrent`) |
| `↑` / `↓` | Move cursor between setting items in the current tab |
| `←` / `→` or `Space` | Cycle through available options for the selected setting |
| `Enter` (`↵`) | Edit folder path or toggle boolean setting |
| `Esc` | Save all changes and close settings |

---

### Multi-File Post Selector (Pixiv / Imgur / Kemono / Instagram / TikTok / Archive.org)
| Key | Action |
| :--- | :--- |
| `↑` / `↓` | Move cursor between "all files" and each attachment |
| `Enter` (`↵`) | Download all files, or the selected attachment |
| `Esc` | Cancel and return |

---

## 2. Configuration File

Path: `~/.config/anpan/config.json`

Anpan writes a JSON file containing exactly the keys documented below (in camelCase). If the file is missing or unreadable, or a value is empty, Anpan uses the defaults listed in section 3 and writes them back on the next save.

---

## 3. Configuration Keys & Options

### Tab 1: General Settings
| Key | Type | Default | Options | Description |
| :--- | :--- | :--- | :--- | :--- |
| `askSaveDir` | bool | `true` | `true`, `false` | Prompt for destination directory before each download |
| `outDir` | string | `~/Downloads` | any path | Default directory where downloaded files are saved |
| `colorTheme` | string | `"bakery"` | `"bakery"`, `"terminal"` | Color theme: cozy bakery palette or 16-color ANSI terminal mode |
| `notifications` | bool | `true` | `true`, `false` | Send desktop notification when downloads complete |
| `autoPaste` | bool | `false` | `true`, `false` | Automatically paste clipboard content when launching Anpan |
| `speedLimit` | string | `"unlimited"` | `"unlimited"`, `"1M"`, `"5M"`, `"10M"`, `"20M"`, `"50M"` | Bandwidth limit applied to aria2c and yt-dlp |

---

### Tab 2: Video Settings (`yt-dlp`)
| Key | Type | Default | Options | Description |
| :--- | :--- | :--- | :--- | :--- |
| `videoContainer` | string | `"mp4"` | `"mp4"`, `"mkv"`, `"webm"` | Output video container format |
| `videoCodec` | string | `"auto"` | `"auto"`, `"av1"`, `"vp9"`, `"avc"` | Preferred video codec encoding |
| `preferQuality` | string | `"ask"` | `"ask"`, `"best"`, `"1080p"`, `"audio"` | Auto-select resolution or prompt for stream quality |
| `subtitles` | string | `"off"` | `"off"`, `"embed"`, `"write"` | Subtitle mode (embed inside container or write standalone `.srt`/`.vtt`) |
| `subLangs` | string | `"vi,en"` | `"vi,en"`, `"all"`, `"en"` | Preferred subtitle language codes |
| `sponsorBlock` | string | `"off"` | `"off"`, `"remove"`, `"mark"` | Auto-skip sponsored segments using SponsorBlock |
| `cookiesBrowser` | string | `"none"` | `"none"`, `"chrome"`, `"firefox"`, `"brave"`, `"edge"`, `"safari"` | Extract browser session cookies to bypass YouTube bot detection |

---

### Tab 3: Audio & Music
| Key | Type | Default | Options | Description |
| :--- | :--- | :--- | :--- | :--- |
| `audioFormat` | string | `"mp3"` | `"mp3"`, `"m4a"`, `"opus"`, `"flac"`, `"wav"` | Output audio encoding format |
| `embedMetadata` | bool | `true` | `true`, `false` | Embed ID3 tags, artist, album, track number, and cover art |
| `lyrics` | string | `"synced"` | `"synced"`, `"off"` | Download synchronized time-stamped `.lrc` lyrics |
| `writeThumbnail` | bool | `false` | `true`, `false` | Save high-resolution album/video cover art as a standalone image |

---

### Tab 4: BitTorrent & `aria2c`
| Key | Type | Default | Options | Description |
| :--- | :--- | :--- | :--- | :--- |
| `aria2c` | bool | `true` | `true`, `false` | Use aria2c for parallel chunk downloads and BitTorrent engine |
| `connections` | int | `16` | `4`, `8`, `16` | Maximum concurrent connections per direct download |
| `torrentSeedRatio` | string | `"off"` | `"off"`, `"1.0"`, `"2.0"`, `"unlimited"` | Seeding stop ratio after torrent completion |
| `defaultSearchCat` | string | `"all"` | `"all"`, `"anime"`, `"movies"`, `"tv"`, `"games"` | Default category active when opening torrent search |
| `defaultSearchSort` | string | `"seeds"` | `"seeds"`, `"size"`, `"size-asc"`, `"peers"`, `"name"`, `"source"` | Default sorting mode for torrent search results |

---

## 4. Desktop & Window Manager Integrations

### Application Launchers (Rofi / dmenu / Walker / Fuzzel)

Anpan registers a desktop entry automatically:

```text
/usr/share/applications/anpan.desktop
~/.local/share/applications/anpan.desktop
```

You can launch `anpan` directly from your application launcher or bind it to a terminal window.

### Hyprland / Sway / i3 Keybinding

Add a hotkey to quickly open `anpan` in your terminal:

**Hyprland (`~/.config/hypr/hyprland.conf`):**
```ini
# Open anpan in a floating terminal
bind = $mainMod, D, exec, kitty --class anpan-float -e anpan
windowrulev2 = float, class:^(anpan-float)$
windowrulev2 = size 1000 650, class:^(anpan-float)$
windowrulev2 = center, class:^(anpan-float)$
```

**i3 / Sway (`~/.config/i3/config`):**
```ini
bindsym $mod+Shift+d exec kitty -e anpan
for_window [app_id="anpan"] floating enable
```
