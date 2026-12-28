---
name: winamp-player
description: Drive the Winamp player that runs in Rex terminal blocks - playback, volume, playlists, skins and colors. Use for requests like "play this folder in winamp", "pause the music", "next track", "what's playing", "skin the player teal", "make winamp look like X", "list winamp skins" or "change the player colors".
---

# Winamp player

## Find the blocks

```sh
rex block ls -A    # flavor noah.winamp.main, .equalizer or .playlist
```

Call a method with `rex block call -b BLOCK METHOD '{...}'`. All blocks show one player, so playback and looks can be set through any of them and show in all three. Only `key` acts on the block it is sent to. With no Winamp block, `winamp open [PATH]` (the binary in the rexamp `winamp/` folder) opens a tab: ask first.

**When testing, set volume 0 or open with `"paused":true`, unless the user says otherwise.**

## Playback

```sh
rex block call -b B status                                       # track, position, playing, volume
rex block call -b B play                                         # also: pause, stop, next, previous
rex block call -b B volume '{"percent":40}'                      # 0 to 100
rex block call -b B seek '{"seconds":90}'
rex block call -b B open '{"path":"/music/album","paused":true}' # replaces the playlist: file, folder or .m3u
rex block call -b B add '{"path":"/music/more.m3u"}'             # appends
rex block call -b B key '{"key":"s"}'                            # presses a key: s shuffle, r repeat
```

Give `path` as an absolute path.

## Skins

```sh
rex block call -b B skins                                  # names, and which is active
rex block call -b B skin '{"name":"Bento","pixels":true}'  # pixels draws the skin's own art in the main window
rex block call -b B skin '{"pixels":false}'                # colors only
rex block call -b B skin '{"name":""}'                     # no skin
```

For a mood or description, list the skins and pick by name. Say which one you picked. If none fits, offer a color theme.

## Colors

```sh
rex block call -b B theme '{"accent":"#008080"}'           # a whole theme from one color
rex block call -b B theme '{"palette":{"background":"#101014","accent":"#ff8800"}}'
rex block call -b B theme '{"accent":"#5a8f3c","points":2}' # points 1-4: hues spread evenly around the color wheel
rex block call -b B theme '{}'                             # back to the skin's colors, or the default
```

Palette names: `background`, `panel`, `screen`, `selection`, `text`, `dim`, `accent`, `highlight`. Missing ones are derived. Named colors are used exactly, so keep text readable.

Of a theme and a skin, the one chosen last decides the colors: choosing a skin drops the theme, and setting a theme colors over the skin. A skin's pixel art still shows under a theme.
