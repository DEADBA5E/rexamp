# acidrack

Two acid bass synths and an analogue-style drum machine, in the spirit of ReBirth RB-338. It plays its own songs and opens ReBirth's `.rbs` songs.

This is the sound engine only. For now it turns songs into audio files. The Rex blocks come next.

It is an original instrument with no code, samples or artwork from ReBirth. It is not affiliated with ReBirth's owners.

## Use it

In this folder, build it with Go and render the example song:

```sh
go build -o acidrack .
./acidrack demo demo.json
./acidrack render demo.json demo.wav
```

`render` also takes a ReBirth 2 song, and says which parts of it were left out:

```sh
./acidrack render song.rbs song.wav
```

No ReBirth songs are included, because they belong to the people who made them. [This collection](https://github.com/pingw33n/rb-songs) has thousands. It states no licence.

## How it works

1. **Bass.** `internal/synth` runs a saw or square wave through a resonant four-pole filter. Slides glide without a new attack, and accents that follow each other open the filter further.
2. **Drums.** Eleven sounds are made from sine waves, square waves and noise. There are no samples.
3. **Sequencer.** `internal/engine` counts steps in samples, so timing does not depend on the screen. It also has the mixer, delay, drive and compressor.
4. **Songs.** `internal/song` keeps songs as JSON that can be edited by hand. `C2!~` is a note with an accent and a slide, and `x...x...` is a row of drum hits.
5. **Import.** `internal/rbs` follows the format description that Propellerhead Software published in 1998. Where real songs differ from it, a comment says so.

## Limits

- The 909 drums, the pattern-controlled filter and the drum sounds of ReBirth mods are left out of imported songs. Most songs use at least one of them.
- Imported songs sound similar to ReBirth, not the same.
- ReBirth 1 songs and MIDI files are refused.
- Songs that are not arranged render as 8 bars.

## Development

```sh
gofmt -l . && go vet ./... && go test -race ./...
REBIRTH_SONGS=/path/to/songs go test -run RealSongs -v ./internal/rbs    # read a folder of real songs
```
