# Keys

## Help

Each block's bottom row lists its most used keys, as many as fit, and ends with `? more`. Press `?` to show every key, over as many rows as needed. The list, wave or sets give up those rows while it is open, and other keys keep working. Press `?` again, or Escape, to close it. Messages and notices still take the bottom row, below the open help. In a search or a new playlist's name, `?` is typed.

## Player

| Input | Action |
| --- | --- |
| Left / Right | Seek 5 s, or 30 s with Shift |
| Click, drag | Seek, scrub |
| Scroll, Up / Down, + / - | Zoom |
| 0-9 | Jump to 0-90% |
| [ / ] | Previous / next cue |
| b | Go back to where you were before seeking, while `↺ b 1:23` shows for 5 s after a seek. Again returns |
| n / p | Next / previous track of the playlist it was started from, or file in the folder |
| r | Shuffle the playlist, or with no playlist the whole library, or go back to its order from the playing track. `⤨` shows it is on |
| Space, or click Play / Pause | Pause or play, also while a track is loading |
| Click ◀◀ / ▶▶ | Previous / next track |
| s | Star the playing track and go to the next one, or remove its star |
| Shift+S | The same for `Best`, which also stars it |
| e | Archive the playing track and go to the next one, or restore it if it is archived |
| c | Open a pane beside the player that shows the cover art of the playing track, or close it. It draws with kitty graphics in Rex, Ghostty, kitty and WezTerm, with inline images in iTerm2, and with colored half blocks elsewhere |
| Ctrl+Z | Undo the last change to the library |
| q | Quit |
| Media keys, headphone buttons, Now Playing (macOS) | Play, pause, next and previous track of the player used last; the Now Playing slider seeks |

## Library

| Key | Action |
| --- | --- |
| b, k, t, a, d, o | Sort by BPM, key, title, artist, time or playlist order (#); again reverses |
| Enter, click a track | Play it from the start. With no player open, a second Enter opens one beside the library |
| Space | Pause or play the player; plays the selected track if none is open |
| g | Go to the playing track, if it is in the list |
| Click a waveform | Play from there, or seek the playing track. While the button is down a white `│` and the Time column show where; release off the waveform or press Escape to cancel |
| Click or drag the index at the right | Jump to the first track at that letter, BPM, key or minute |
| Up / Down | Move; hold to repeat |
| / , Escape | Search, clear |
| Tab | Next playlist |
| Left / Right | Page up / down |

The index at the right follows the sort: letters for title and artist, and buckets of 10 BPM, Camelot keys or minutes. `#` holds titles that start with a digit or symbol, before A, and `ℵ` those in other scripts, such as Cyrillic or Japanese, after Z. A bright label has tracks, a dim one has none, and the blue one marks the track at the top of the list. When the block is too short for every label, the ones with the fewest tracks give way.

## Sets

The sets block lists the folders and playlists of a library, with `Starred`, `Best` and `Archive`, which has every archived track. The columns count the tracks left to star or archive, the starred and the archived ones. `✓` means none are left. A folder counts a track once, even if several of its sets have it.

The block remembers which folders are closed until you close the block itself.

| Input | Action |
| --- | --- |
| Up / Down, click | Show the playlist in the library block |
| Enter | Play its first track that is neither starred nor archived |
| . | Go to the next playlist with tracks left and play it. Also works in the library |
| Left / Right, click a folder | Close or open a folder |
| s, Shift+S, e, Space, n, p | Star, best, archive, pause, next and previous, for the playing track |
| Ctrl+Z | Undo the last change to the library |

It controls the library block used last. A block that shows `Starred`, `Best` or `Archive` is left alone while there is another one. Playlists in folders have no tab in the library, except the open one.

## Stars

| Key | Action |
| --- | --- |
| s | Star the selected or marked tracks, or remove their stars if all have one |
| Shift+S | Add them to `Best` and star them, or take them out of `Best` if all are in it |

Starring one track moves on to the next. If it is playing, so does the player, which stays paused if it was paused.

Starred tracks stay in their lists with a ★. They are also in a playlist called `Starred`, which you can reorder. The best ones have ★★ and are in `Best` too. A track you take out of `Best` keeps its star, and removing the star takes it out of both. Archiving a track does that too, and starring an archived track restores it.

## Archive

Archive the tracks you don't want. They disappear from every list, and playback skips them.

| Key | Action |
| --- | --- |
| e | Archive the selected or marked tracks, or restore them if they are archived |
| Shift+E | Show only archived tracks, then everything, then hide them again |

Tracks stay in their playlists while archived, and no file is deleted. Tabs show how many are hidden. The archive is a playlist called `Archive` in the `.cdb` library, so other tools can read it.

## Undo

Ctrl+Z, or `u` in the library, takes back the last star, best, archive or playlist change, from whichever block you made it in. Press it again to go further back. It also works after a restart, because every change is saved in the library's CDB activity history.

It stops with a message if another program changed that playlist since. New playlists can't be undone.

## Playlists

Press `n` in the library to name a new playlist. It opens in its own block. `w` does the same for the playlist you are looking at, and so does:

```sh
rex block new noah.rekordbox.library '{"path":"/music/library.cdb","playlist":"NYE"}'
```

Drag tracks from one library block to another to add them. Between blocks side by side they land on the row under the pointer. Between blocks one above the other they go at the end, because Rex does not report where a drag is once it leaves its block.

| Input | Action |
| --- | --- |
| Drag, Shift+Up / Shift+Down | Reorder, when sorted by # |
| x, Shift+click | Mark several tracks to drag, move or copy together |
| y, then v | Copy, then paste into any playlist |
| Backspace | Remove from the playlist |

When a track ends, the player goes on to the next one, in the playlist's saved order even if the block is sorted by something else. Reordering while it plays counts. It stops after the last track, and skips missing files. Tracks started from All follow their folder instead.

Press `r` in the player to shuffle: the next track is then a random one from the same playlist, or from the whole library when no playlist is playing, as the view shows it. Every track plays once before any plays again, and tracks added in the meantime join the ones left. `p` goes back through the tracks played. Shuffle stays on for the block until you turn it off.

Changes are saved to the `.cdb` library straight away. `.m3u` files are not changed.
