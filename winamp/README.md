# winamp

A music player in the style of Winamp 2 that runs as blocks in the Rex terminal. It has the clock and spectrum, the ten-band equalizer and the playlist.

It is drawn from scratch and has no code or artwork from Winamp. It is not affiliated with Winamp's owners.

<img src="docs/screenshot.png" width="400" alt="The main window, equalizer and playlist stacked in Rex">

## Use it

In this folder, build it with Go, install `ffmpeg`, and add the plugin to Rex once:

```sh
go build -o winamp .
ln -s "$PWD/rex/winamp.lua" ~/.config/rex/winamp.lua
echo 'rex.plugin({ name = "winamp", module = "winamp" })' >> ~/.config/rex/init.lua
rex config reload
```

Then, in a Rex terminal, open a file, a folder or an `.m3u` playlist. A new tab opens with the player in a narrow column beside a terminal:

```sh
./winamp open ~/Music
```

`./winamp open` without a path opens the playlist from last time. [docs/keys.md](docs/keys.md) lists every key.

## Skins

Put classic Winamp 2 skins, `.wsz` or `.zip` files, in `rexwinamp/skins` in your user settings folder, or set `"skins"` in `winamp.json` to another folder. Then press `k` for the next skin and `Shift+K` for none.

A skin colors every block: the window, buttons, clock, sliders, equalizer, spectrum and playlist take their colors from its bitmaps, with text kept readable. Press `p` to see the skin's own pixels in the main window instead, two to a cell, with the clock, title, sliders and buttons drawn from its sprites. They are as sharp as the block is wide: at 275 columns, one cell is one pixel across.

To see a skin without the player, print it:

```sh
./winamp skin Some_Skin.wsz -pixel -cols 100
```

For some music to try it with, [The WIRED CD](https://archive.org/details/The_WIRED_CD_Rip_Sample_Mash_Share-2769) has 16 tracks under Creative Commons licences.

## Colors

The `theme` method colors every block, over a skin's colors (its pixels still show). Give it one color to derive the rest from, or colors by name (`background`, `panel`, `screen`, `selection`, `text`, `dim`, `accent`, `highlight`), or nothing to go back. With `accent`, `points` picks the harmony: 1 (the default) keeps one hue, 2 gives the accent and highlight colors the opposite hue, and 3 spreads three hues 120 degrees apart:

```sh
rex block call -b BLOCK theme '{"accent":"#008080"}'
rex block call -b BLOCK theme '{"accent":"#5a8f3c","points":3}'
rex block call -b BLOCK theme '{}'
```

## Agent skill

[skill/SKILL.md](skill/SKILL.md) teaches Claude Code to drive the player: playback, playlists, skins and colors. To install it, run this in this folder:

```sh
ln -s "$PWD/skill" ~/.claude/skills/winamp-player
```

## How it works

1. **Blocks.** `rex/winamp.lua` gives Rex three blocks: `noah.winamp.main`, `noah.winamp.equalizer` and `noah.winamp.playlist`. They all show the same player, so open any of them, in any layout.
2. **Helper.** The blocks talk to one background program, `winamp serve`, which holds the playlist, draws the blocks and plays the sound. The music stops when the last block closes.
3. **Audio.** `ffmpeg` decodes each track, so any format it knows will play. The equalizer is ten peaking filters, and changes are heard within about 0.15 seconds.
4. **Settings.** The playlist, volume, equalizer, skin and theme are saved in `rexwinamp/winamp.json` in your user settings folder. Your music files are never changed.

Every block has the methods `open`, `add`, `play`, `pause`, `stop`, `next`, `previous`, `seek`, `volume`, `skins`, `skin`, `theme`, `key` and `status`. `skins` lists the installed skins. `skin` takes a `name` in the skins folder or a path, or `""` for none, and `pixels` true or false:

```sh
rex block call -b BLOCK open '{"path":"/music/album","paused":true}'
```

## Limits

- Skins are the classic Winamp 2 kind only. Modern `.wal` skins, the window shapes of `region.txt`, the shaded window modes and animated parts are not drawn, and neither are the equalizer and playlist in pixels: they take the skin's colors.
- No plugins, streams or media library.
- A whole track is decoded before it plays, which takes a moment and about 10 MB of memory per minute.
- Text that takes two columns per character, such as Japanese, shows as `?`.
- Tested on Rex `1.1.0-preview.4`, whose Lua plugin API is not documented yet.

## Development

```sh
gofmt -l . && go vet ./... && go test ./...
go build -o winamp .
pkill -f 'winamp serve'    # then press a key in a block to load the new build
```
