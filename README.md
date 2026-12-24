# rexamp

DJ music player as rex blocks

A player with a seekable 3-band waveform, and a library browser that sorts by BPM and key.

![The library browser beside the player in Rex](docs/screenshot.png)

    go build -o wave . && ./wave [-volume 0.5] [-db library.cdb] FILE

`wave browse [FOLDER]` in another pane picks files for the running player.

## Rex block

`rex/wave.lua` declares the block type `noah.wave.player`. All its panes share one `wave serve` process. To install it, build the binary, link the file, add the plugin to `~/.config/rex/init.lua` and reload:

    go build -o wave .
    ln -s "$PWD/rex/wave.lua" ~/.config/rex/wave.lua
    echo 'rex.plugin({ name = "wave", module = "wave" })' >> ~/.config/rex/init.lua
    rex config reload

After rebuilding only the binary, run `pkill -f 'wave serve'` and press a key in a pane to load it. Tested on Rex `1.1.0-preview.4`; the Lua plugin API is not documented yet.

    rex block new noah.wave.player '{"path":"/music/track.flac"}'
    rex block call -b BLOCK open '{"path":"/music/other.flac","paused":true}'

`noah.wave.library` lists a `.cdb` library beside it. Enter, Space or a click plays a track in the last used player pane. It reloads when the library file changes.

    rex block new noah.wave.library '{"path":"/music/library.cdb"}'

| Key | Action |
| --- | --- |
| b, k, t, a, d, o | Sort by BPM, key, title, artist, time or playlist order (#); again reverses |
| Click or drag a waveform | Play from there, or seek the playing track |
| Up / Down | Move; hold to repeat |
| / , Escape | Search, clear |
| Tab | Next playlist |
| Left / Right | Page up / down |

### Playlists

Press `n` in the library to name a new playlist. It opens in its own block. `w` does the same for the playlist you are looking at, and so does:

    rex block new noah.wave.library '{"path":"/music/library.cdb","playlist":"NYE"}'

Drag tracks from one library block to another to add them. Between blocks side by side they land on the row under the pointer. Between blocks one above the other they go at the end, because Rex does not report where a drag is once it leaves its block.

| Input | Action |
| --- | --- |
| Drag, Shift+Up / Shift+Down | Reorder, when sorted by # |
| x, Shift+click | Mark several tracks to drag, move or copy together |
| y, then v | Copy, then paste into any playlist |
| Backspace | Remove from the playlist |
| u | Undo changes made in this block |

When a track ends, the player goes on to the next one, in the playlist's saved order even if the block is sorted by something else. Reordering while it plays counts. It stops after the last track, and skips missing files. Tracks started from All follow their folder instead.

Changes are saved to the `.cdb` library straight away. `.m3u` files are not changed.

The player's methods are `open`, `seek`, `toggle` and `status`.

## Use

Needs `ffmpeg` on the PATH. If a `*.cdb` library sits above the file and lists it, the waveform, beats, cues and phrases come from there. Otherwise the waveform is computed from the audio.

| Input | Action |
| --- | --- |
| Left / Right | Seek 5 s, or 30 s with Shift |
| Click, drag | Seek, scrub |
| Scroll, Up / Down, + / - | Zoom |
| 0-9 | Jump to 0-90% |
| [ / ] | Previous / next cue |
| n / p | Next / previous track of the playlist it was started from, or file in the folder |
| Space | Pause or play |
| q | Quit |

Libraries are read and checked by the [CDB](https://github.com/DEADBA5E/CDB) module. A library from an older CDB version is refused with a message.
