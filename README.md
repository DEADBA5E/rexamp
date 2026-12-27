# rexamp

Music apps that run as blocks in the [Rex](https://www.superlogical.com/rex) terminal. These are demos, so expect rough edges.

| Project | What it does |
| --- | --- |
| [rekordbox](rekordbox) | A rekordbox-style DJ music player and library browser with waveforms, BPM, key, playlists, stars and an archive |
| [winamp](winamp) | A Winamp-style player with a spectrum, a ten-band equalizer and a playlist |
| [foobar2000](foobar2000) | A foobar2000-style player with playlists in tabs, an album list and track properties |
| [acidrack](acidrack) | Two acid bass synths and a drum machine, stacked in a rack. It also opens ReBirth's `.rbs` songs |
| [tracker](tracker) | A ProTracker-style music tracker that edits `.mod` files and also plays `.s3m` files |

### rekordbox

![rekordbox's sets, player and two playlist browsers in Rex](rekordbox/docs/screenshot.png)

### winamp

<img src="winamp/docs/screenshot.png" width="400" alt="Winamp's main window, equalizer and playlist stacked in Rex">

### foobar2000

![foobar2000's controls, album list, properties and playlist in Rex](foobar2000/docs/screenshot.png)

### acidrack

<img src="acidrack/docs/screenshot.png" width="600" alt="Acidrack's transport, two basses and drums stacked in Rex">

### tracker

![The tracker's pattern, samples and scopes in Rex](tracker/docs/screenshot.png)

## Layout

Each project is a separate Go program in its own folder, with its own `go.mod`, README and list of keys. Run its commands from that folder. They share no code, so one can change without breaking the others.

They all work the same way. A Lua file in `rex/` tells Rex about the blocks. The blocks talk to one background program, which draws them and plays the sound. To start a new project, copy that shape.

## Licence

[MIT](LICENSE). The tracker's players are ports of BSD-licensed code, as its README explains.
