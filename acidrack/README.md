# acidrack

Two acid bass synths and an analogue-style drum machine, in the spirit of ReBirth RB-338. It plays its own songs and opens ReBirth's `.rbs` songs.

It runs as four blocks in the Rex terminal.

![The transport, two basses and drums stacked in Rex](docs/screenshot.png)

It is an original instrument with no code, samples or artwork from ReBirth. It is not affiliated with ReBirth's owners.

## Use it

In this folder, build it with Go and add the plugin to Rex once:

```sh
go build -o acidrack .
ln -s "$PWD/rex/acidrack.lua" ~/.config/rex/acidrack.lua
echo 'rex.plugin({ name = "acidrack", module = "acidrack" })' >> ~/.config/rex/init.lua
rex config reload
```

Then, in a Rex terminal:

```sh
./acidrack demo ~/Music/acidrack/demo.json    # writes a short example song
./acidrack open ~/Music/acidrack/demo.json    # opens it in a new tab
```

`open` with a new name ending in `.json` starts a song with a few patterns to change. [docs/keys.md](docs/keys.md) lists every key.

`open` also takes a ReBirth 2 song, and says which parts of it were left out. It is saved beside the original as `NAME.acidrack.json`, and the `.rbs` file is never changed.

`./acidrack render FILE OUT.wav` writes either kind of song as audio.

No ReBirth songs are included, because they belong to the people who made them. [This collection](https://github.com/pingw33n/rb-songs) has thousands. It states no licence.

## How it works

1. **Blocks.** `rex/acidrack.lua` gives Rex four blocks: `noah.acidrack.transport`, `noah.acidrack.bass1`, `noah.acidrack.bass2` and `noah.acidrack.drums`. Blocks with the same file share one song.
2. **Helper.** The blocks talk to one background program, `acidrack serve`, which holds the songs, draws the blocks and plays the sound.
3. **Bass.** `internal/synth` runs a saw or square wave through a resonant four-pole filter. Slides glide without a new attack, and accents that follow each other open the filter further.
4. **Drums.** Eleven sounds are made from sine waves, square waves and noise. There are no samples.
5. **Sequencer.** `internal/engine` counts steps in samples, so timing does not depend on the screen. It also has the mixer, delay, drive and compressor.
6. **Songs.** `internal/song` keeps songs as JSON that can be edited by hand. `C2!~` is a note with an accent and a slide, and `x...x...` is a row of drum hits.
7. **Import.** `internal/rbs` follows the format description that Propellerhead Software published in 1998. Where real songs differ from it, a comment says so.

Each block has the methods `open`, `play`, `stop`, `turn`, `key` and `status`:

```sh
rex block call -b BLOCK turn '{"knob":"bass1.cutoff","value":90}'
```

## Limits

- Arranged songs play, but their arrangement cannot be edited yet. A knob you turn while one plays holds until it stops. Press `m` on the transport to loop patterns instead, which keeps your changes.
- The 909 drums, the pattern-controlled filter and the drum sounds of ReBirth mods are left out of imported songs. Most songs use at least one of them.
- Imported songs sound similar to ReBirth, not the same.
- ReBirth 1 songs and MIDI files are refused.
- Songs that are not arranged render as 8 bars.
- Notes played on the keyboard have a fixed length, because Rex plugins do not hear a key being let go.
- Tested on Rex `1.1.0-preview.4`, whose Lua plugin API is not documented yet.

## Development

```sh
gofmt -l . && go vet ./... && go test -race ./...
go build -o acidrack .
pkill -f 'acidrack serve'    # then press a key in a block to load the new build
REBIRTH_SONGS=/path/to/songs go test -run RealSongs -v ./internal/rbs    # read a folder of real songs
```
