# RexTracker

A ProTracker-style music tracker that runs as blocks in the Rex terminal. It plays, edits and saves `.mod` files, and plays `.s3m` files.

![The pattern, samples and scopes in Rex](docs/screenshot.png)

## Use it

In this folder, build it with Go, install `ffmpeg` to load samples, and add the plugin to Rex once:

```sh
go build -o rextracker .
ln -s "$PWD/rex/tracker.lua" ~/.config/rex/tracker.lua
echo 'rex.plugin({ name = "tracker", module = "tracker" })' >> ~/.config/rex/init.lua
rex config reload
```

Then, in a Rex terminal:

```sh
./rextracker demo ~/Music/RexTracker/demo.mod    # writes a short example song
./rextracker open ~/Music/RexTracker/demo.mod    # opens it in a new tab
```

`open` with a new file name starts a song with nine built-in samples. [docs/keys.md](docs/keys.md) lists every key.

## How it works

1. **Blocks.** `rex/tracker.lua` gives Rex three blocks: `noah.tracker.pattern`, `noah.tracker.samples` and `noah.tracker.scopes`. Blocks with the same file share one song.
2. **Helper.** The blocks talk to one background program, `rextracker serve`, which holds the songs, draws the blocks and plays the sound. The design comes from [rekordbox](../rekordbox).
3. **Playback.** `internal/replay` is a Go port of [Micromod](https://github.com/martincameron/micromod) by Martin Cameron. `internal/s3m` does the same for his IBXM player's S3M support. Tests check that their output is identical to the C versions'.
4. **Saving.** Ctrl+S writes the `.mod`. Unsaved changes are also kept in a hidden `.NAME.mod.autosave` file and come back when you reopen the song.

Each block can be controlled from the command line with the methods `open`, `play`, `stop`, `key` and `status`. The samples block also has `load`:

```sh
rex block call -b BLOCK load '{"path":"/music/kick.wav","slot":7}'
```

`rextracker render SONG.mod OUT.wav` writes a song as audio.

## Limits

- It edits 31-sample `.mod` files with 1 to 16 channels. New songs have 4. Older 15-sample modules and XM and IT files are refused.
- `.s3m` files can be played, muted and jammed over, but not edited. Their AdLib instruments are silent.
- Samples are 8-bit mono and at most 128 KB, about 8 seconds. Loaded files are converted and made as loud as possible.
- Notes ring until the sample ends or another note replaces them, because `.mod` has no note-off. Use `C00` to silence one.
- Tested on Rex `1.1.0-preview.4`, whose Lua plugin API is not documented yet.

## Development

```sh
gofmt -l . && go vet ./... && go test -race ./...
MICROMOD=/path/to/micromod go test ./internal/...    # compare with the C versions
go build -o rextracker .
pkill -f 'rextracker serve'    # then press a key in a block to load the new build
```

## Licence

[MIT](../LICENSE). The players are derived from Micromod and IBXM, under the BSD licence in [internal/replay/LICENSE.micromod](internal/replay/LICENSE.micromod).
