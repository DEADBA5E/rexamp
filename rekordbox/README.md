# rekordbox

A DJ music player and library browser in the style of rekordbox, that run as blocks in the Rex terminal.

![The sets, the player and two playlist browsers in Rex](docs/screenshot.png)

## Motivation

Picking the next track means seeing its waveform, BPM and key, and hearing it. DJ apps do that in a big window of their own. This project does it in the terminal, next to your other work, and saves playlists in an open [CDB](https://github.com/DEADBA5E/CDB) library that other tools can read.

## How it works

Build it with Go, install `ffmpeg`, and play a file in any terminal:

```sh
go build -o rekordbox .
./rekordbox ~/Music/track.flac
```

`./rekordbox browse ~/Music` in another pane picks files for the running player.

`./rekordbox open ~/Music/track.flac` or `./rekordbox open ~/Music/library.cdb` in a Rex terminal opens the blocks in a new tab: the player beside the library and its sets for a track, or the library beside the sets for a `.cdb` file. `./rekordbox -player open ~/Music/library.cdb` adds an empty player beside the library.

To use the blocks, add the plugin to Rex once:

```sh
go build -o rekordbox .
ln -s "$PWD/rex/rekordbox.lua" ~/.config/rex/rekordbox.lua
echo 'rex.plugin({ name = "rekordbox", module = "rekordbox" })' >> ~/.config/rex/init.lua
rex config reload
```

Then open the player, a library, and its folders and playlists beside it:

```sh
rex block new noah.rekordbox.player '{"path":"/music/track.flac"}'
rex block new noah.rekordbox.library '{"path":"/music/library.cdb"}'
rex block new noah.rekordbox.tree '{"path":"/music/library.cdb"}'
```

1. **Blocks.** `rex/rekordbox.lua` tells Rex about the three blocks. All of them talk to one background program, `rekordbox serve`, which draws them. It starts `rekordbox audio`, which plays the sound and keeps playing for a few seconds when `rekordbox serve` stops, so a restarted `rekordbox serve` takes the music over without a gap. `rekordbox -inprocess serve` plays in `rekordbox serve` itself.
2. **Media keys.** On macOS, `rekordbox audio` takes the play, pause, next and previous keys, headphone buttons and the Now Playing controls, and shows the track in Now Playing. They drive the visible player used last. Elsewhere there is no such integration.
3. **Audio.** `ffmpeg` decodes the file, so any format it knows will play.
4. **Waveform.** If a `.cdb` library above the file lists it, the waveform, beats, cues and phrases come from there. Otherwise the waveform is computed from the audio, and a track with no beat grid has its beats found in the audio while it plays.
5. **Library.** The library block lists a `.cdb` file's tracks and sorts them by BPM or key. Drag tracks between blocks to build a playlist. Changes are saved straight away.
6. **Sets.** The sets block walks through the playlists one by one, to star or archive every track.
7. **Cover art.** `c` in the player opens a pane beside it that runs `rekordbox cover`, which shows the playing track's cover, embedded in the file or in its folder, and follows the player. It works in any terminal: `rekordbox cover` draws with kitty graphics or iTerm2 inline images where the terminal has them, else with colored half blocks. `REKORDBOX_COVER=kitty`, `iterm` or `blocks` picks one.

[docs/keys.md](docs/keys.md) lists every key. The player block also has the methods `open`, `seek`, `toggle`, `play`, `pause`, `cover` and `status`. `play` and `pause` set the state, so a script and a person cannot undo each other:

```sh
rex block call -b BLOCK open '{"path":"/music/other.flac","paused":true}'
```

Tested on Rex `1.1.0-preview.4`; its Lua plugin API is not documented yet. A library from an older CDB version is refused with a message.

## Development

`rekordbox audio` keeps running across rebuilds. Changing `internal/audio`, `internal/rhythm` or the protocol in `internal/audiod` means raising `audiod.Version`, so the next `rekordbox serve` replaces it, or stopping it with `pkill -f 'rekordbox audio'`.

```sh
go test ./...
go build -o rekordbox .
pkill -f 'rekordbox serve'   # the plugin restarts it with the new build, and the music plays on
```

`REKORDBOX_MEDIA_TEST=1 go test ./internal/media` registers with the real MediaPlayer framework, which makes the test process a media key target while it runs, so plain `go test` skips it.
