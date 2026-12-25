# Keys

## Player

| Input | Action |
| --- | --- |
| Left / Right | Seek 5 s, or 30 s with Shift |
| Click, drag | Seek, scrub |
| Scroll, Up / Down, + / - | Zoom |
| 0-9 | Jump to 0-90% |
| [ / ] | Previous / next cue |
| n / p | Next / previous track of the playlist it was started from, or file in the folder |
| Space, or click Play / Pause | Pause or play, also while a track is loading |
| Click ◀◀ / ▶▶ | Previous / next track |
| e | Archive the playing track and go to the next one, or restore it if it is archived |
| q | Quit |

## Library

| Key | Action |
| --- | --- |
| b, k, t, a, d, o | Sort by BPM, key, title, artist, time or playlist order (#); again reverses |
| Enter, click a track | Play it from the start |
| Space | Pause or play the player; plays the selected track if none is open |
| Click or drag a waveform | Play from there, or seek the playing track |
| Up / Down | Move; hold to repeat |
| / , Escape | Search, clear |
| Tab | Next playlist |
| Left / Right | Page up / down |

## Archive

Archive the tracks you don't want. They disappear from every list, and playback skips them.

| Key | Action |
| --- | --- |
| e | Archive the selected or marked tracks, or restore them if they are archived |
| Shift+E | Show only archived tracks, then everything, then hide them again |
| u | Undo |

Tracks stay in their playlists while archived, and no file is deleted. Tabs show how many are hidden. The archive is a playlist called `Archive` in the `.cdb` library, so other tools can read it.

## Playlists

Press `n` in the library to name a new playlist. It opens in its own block. `w` does the same for the playlist you are looking at, and so does:

```sh
rex block new noah.wave.library '{"path":"/music/library.cdb","playlist":"NYE"}'
```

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
