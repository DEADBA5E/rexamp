# foobar2000

A music player in the style of foobar2000 that runs as blocks in the Rex terminal. It has playlists in tabs, an album list, properties and every playback order.

It is drawn from scratch and has no code or artwork from foobar2000. It is not affiliated with foobar2000's author.

![The controls, album list, properties and playlist in Rex](docs/screenshot.png)

## Use it

In this folder, build it with Go, install `ffmpeg`, and add the plugin to Rex once:

```sh
go build -o foobar2000 .
ln -s "$PWD/rex/foobar2000.lua" ~/.config/rex/foobar2000.lua
echo 'rex.plugin({ name = "foobar2000", module = "foobar2000" })' >> ~/.config/rex/init.lua
rex config reload
```

Then, in a Rex terminal, open a file, a folder or an `.m3u` playlist in a new tab:

```sh
./foobar2000 open ~/Music
```

The first folder you open also becomes the library that the album list shows. `./foobar2000 open` without a path opens the playlists from last time. [docs/keys.md](docs/keys.md) lists every key.

For some music to try it with, [The WIRED CD](https://archive.org/details/The_WIRED_CD_Rip_Sample_Mash_Share-2769) has 16 tracks under Creative Commons licences.

## How it works

1. **Blocks.** `rex/foobar2000.lua` gives Rex four blocks: `noah.foobar.controls`, `noah.foobar.albums`, `noah.foobar.playlist` and `noah.foobar.properties`. They all show the same player, so open any of them, in any layout.
2. **Helper.** The blocks talk to one background program, `foobar2000 serve`, which holds the playlists, draws the blocks and plays the sound. The music stops when the last block closes.
3. **Audio.** `ffmpeg` decodes each track, so any format it knows will play. `ffprobe` reads the tags.
4. **Settings.** Playlists, the library's folder, the order and the volume are saved in `rexfoobar/foobar2000.json` in your user settings folder. Tags are kept in `rexfoobar/tags.json` in your user cache folder, and a file is read again only when it changes. Your music files are never changed.

Every block has the methods `open`, `add`, `play`, `pause`, `stop`, `next`, `previous`, `seek`, `volume`, `key` and `status`:

```sh
rex block call -b BLOCK open '{"path":"/music/album","paused":true}'
```

## Limits

- No components, title formatting, ReplayGain, output settings, tag editing or streams.
- The library is one folder, and new files in it show up after a restart or after choosing the folder again.
- A whole track is decoded before it plays, which takes a moment and about 10 MB of memory per minute.
- Text that takes two columns per character, such as Japanese, shows as `?`.
- Tested on Rex `1.1.0-preview.4`, whose Lua plugin API is not documented yet.

## Development

```sh
gofmt -l . && go vet ./... && go test ./...
go build -o foobar2000 .
pkill -f 'foobar2000 serve'    # then press a key in a block to load the new build
```
