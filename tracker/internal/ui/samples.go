package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"rextracker/internal/audio"
	"rextracker/internal/desk"
	"rextracker/internal/mod"
	"rextracker/internal/replay"
)

const (
	waveRows = 8
	// ! Long samples are drawn from some of their points, because this runs for every frame.
	pointsPerDot = 32
)

type prompt struct {
	label string
	text  string
	done  func(ctx context.Context, text string) error
}

type Samples struct {
	base
	top    int
	prompt *prompt
	drag   int
}

func (s *Samples) sample() *mod.Sample { return &s.desk.Song.Samples[s.desk.Sample-1] }

func (s *Samples) listRows() int {
	if s.height < waveRows*2 {
		return max(1, s.height-2)
	}
	return s.height - waveRows - 3
}

func (s *Samples) waveTop() int  { return s.listRows() + 2 }
func (s *Samples) hasWave() bool { return s.height >= waveRows*2 }

func (s *Samples) Handle(ctx context.Context, e Event) error {
	s.message = ""
	if e.Mouse != "" {
		return s.mouse(e)
	}
	if s.prompt != nil {
		return s.typePrompt(ctx, e.Key)
	}
	if handled, err := s.common(e.Key); handled {
		return err
	}
	if s.desk.ReadOnly() && (e.Key == "l" || e.Key == "r" || e.Key == "t") {
		return desk.ErrReadOnly
	}
	switch e.Key {
	case "up", "-":
		s.desk.SelectSample(s.desk.Sample - 1)
	case "down", "=":
		s.desk.SelectSample(s.desk.Sample + 1)
	case "left":
		return s.volume(-1)
	case "right":
		return s.volume(1)
	case "shift+left":
		return s.volume(-8)
	case "shift+right":
		return s.volume(8)
	case "[":
		return s.finetune(-1)
	case "]":
		return s.finetune(1)
	case "enter":
		s.desk.Jam(s.desk.Score.HearAt())
	case "space":
		s.toggle(0)
	case "o":
		return s.toggleLoop()
	case "l":
		s.prompt = &prompt{label: "Load audio file: ", text: "~/", done: s.Load}
	case "r":
		s.prompt = &prompt{label: "Name: ", text: mod.Text(s.sample().Name[:]), done: func(_ context.Context, text string) error {
			return s.desk.EditSample(func(smp *mod.Sample) { mod.SetText(smp.Name[:], text) })
		}}
	case "t":
		s.prompt = &prompt{label: "Song title: ", text: mod.Text(s.desk.Song.Title[:]), done: func(_ context.Context, text string) error {
			return s.desk.Edit(func(song *mod.Song) error { mod.SetText(song.Title[:], text); return nil })
		}}
	case "backspace", "delete":
		return s.desk.EditSample(func(smp *mod.Sample) { *smp = mod.Sample{LoopLen: 2} })
	}
	return nil
}

func (s *Samples) volume(by int) error {
	return s.desk.EditSample(func(smp *mod.Sample) {
		smp.Volume = uint8(min(max(int(smp.Volume)+by, 0), mod.MaxVolume))
	})
}

func (s *Samples) finetune(by int) error {
	return s.desk.EditSample(func(smp *mod.Sample) {
		smp.Finetune = uint8(min(max(smp.Fine()+by, -8), 7)) & 0xf
	})
}

func (s *Samples) toggleLoop() error {
	return s.desk.EditSample(func(smp *mod.Sample) {
		if _, length := replay.Loop(smp); length > 0 {
			smp.LoopStart, smp.LoopLen = 0, 2
		} else {
			smp.LoopStart, smp.LoopLen = 0, len(smp.Data)
		}
	})
}

// Load puts an audio file in the selected sample.
func (s *Samples) Load(ctx context.Context, path string) error {
	path = expand(path)
	data, cut, err := audio.Sample(ctx, path)
	if err != nil {
		return err
	}
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	s.message = "Loaded " + name
	if cut {
		s.message = "Loaded the first 8 seconds of " + name + ", the most a sample can hold"
	}
	return s.desk.EditSample(func(smp *mod.Sample) {
		*smp = mod.Sample{Volume: mod.MaxVolume, LoopLen: 2, Data: data}
		mod.SetText(smp.Name[:], name)
	})
}

func expand(path string) string {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	return path
}

// complete extends a path as far as the files that match it agree.
func complete(path string) string {
	dir, prefix := filepath.Split(path)
	entries, err := os.ReadDir(expand(dir))
	if err != nil {
		return path
	}
	found, count := "", 0
	for _, e := range entries {
		name := e.Name()
		if len(name) < len(prefix) || !strings.EqualFold(name[:len(prefix)], prefix) || prefix == "" && name[0] == '.' {
			continue
		}
		if e.IsDir() {
			name += "/"
		}
		if count++; count == 1 {
			found = name
		}
		same := 0
		for same < min(len(found), len(name)) && found[same] == name[same] {
			same++
		}
		found = found[:same]
	}
	if len(found) < len(prefix) {
		return path
	}
	return dir + found
}

func (s *Samples) typePrompt(ctx context.Context, key string) error {
	p := s.prompt
	switch key {
	case "escape":
		s.prompt = nil
	case "enter":
		s.prompt = nil
		return p.done(ctx, p.text)
	case "backspace":
		if r := []rune(p.text); len(r) > 0 {
			p.text = string(r[:len(r)-1])
		}
	case "tab":
		if strings.HasPrefix(p.label, "Load") {
			p.text = complete(p.text)
		}
	case "space":
		p.text += " "
	default:
		if letter, ok := strings.CutPrefix(key, "shift+"); ok && len(letter) == 1 {
			key = strings.ToUpper(letter)
		}
		if len([]rune(key)) == 1 {
			p.text += key
		}
	}
	return nil
}

func (s *Samples) mouse(e Event) error {
	if s.desk.Score.Samples() == 0 {
		return nil
	}
	size := s.desk.Score.Sample(s.desk.Sample).Size
	at := min(max(0, e.X), s.width) * size / max(1, s.width) &^ 1
	switch e.Mouse {
	case "wheelup":
		s.desk.SelectSample(s.desk.Sample - 1)
	case "wheeldown":
		s.desk.SelectSample(s.desk.Sample + 1)
	case "press":
		s.drag = -1
		if row := e.Y - 1; row >= 0 && row < s.listRows() {
			s.desk.SelectSample(s.top + row + 1)
			s.desk.Jam(s.desk.Score.HearAt())
		} else if s.hasWave() && e.Y >= s.waveTop() && e.Y < s.waveTop()+waveRows {
			s.drag = at
		}
	case "release":
		from, to := min(s.drag, at), max(s.drag, at)
		if s.drag < 0 || to-from < 4 {
			return nil
		}
		s.drag = -1
		if s.desk.ReadOnly() {
			return nil
		}
		return s.desk.EditSample(func(smp *mod.Sample) { smp.LoopStart, smp.LoopLen = from, to-from })
	}
	return nil
}

func (s *Samples) Frame() Frame {
	rows := blank(s.width, s.height)
	if s.height < 4 || s.width < 20 {
		return rows
	}
	n := s.listRows()
	count := s.desk.Score.Samples()
	s.top = min(max(s.top, s.desk.Sample-n), s.desk.Sample-1, max(0, count-n))
	rows.put(0, 0, "   Sample", gray)
	rows.putRight(0, "size vol  tune loop", gray)
	for i := range min(n, count-s.top) {
		s.row(rows, i+1, s.top+i+1)
	}
	if s.hasWave() && count > 0 {
		s.wave(rows)
	}
	if s.prompt != nil {
		x := rows.put(0, s.height-1, s.prompt.label, blue)
		text := []rune(s.prompt.text)
		if over := x + len(text) + 1 - s.width; over > 0 {
			text = text[min(over, len(text)):]
		}
		x = rows.put(x, s.height-1, string(text), white)
		if x < s.width {
			rows[s.height-1][x].reverse = true
		}
		return rows
	}
	if s.desk.ReadOnly() {
		s.footer(rows, "enter hear  ↑↓ choose  space play song")
		return rows
	}
	s.footer(rows, "enter hear  ←→ volume  [ ] fine  o loop  l load  r rename  t title  bksp remove")
	return rows
}

func (s *Samples) row(rows Frame, y, n int) {
	smp := s.desk.Score.Sample(n)
	shade, detail := white, gray
	if smp.Size == 0 {
		shade, detail = faint, faint
	}
	if n == s.desk.Sample {
		rows.fill(y, cursor)
	}
	rows.put(0, y, sampleNumber(s.desk, n), blue)
	rows.put(3, y, smp.Name, shade)
	loop := "   -"
	if smp.LoopLen > 0 {
		loop = " yes"
	}
	rows.putRight(y, fmt.Sprintf(" %6d %3d %5s %s", smp.Size, smp.Volume, smp.Tune, loop), detail)
}

func (s *Samples) wave(rows Frame) {
	smp := s.desk.Score.Sample(s.desk.Sample)
	if smp.Size == 0 {
		text := "Empty"
		if !s.desk.ReadOnly() {
			text = "Empty. Press l to load an audio file"
		}
		rows.put(0, s.waveTop()+waveRows/2, text, gray)
		return
	}
	c := newCanvas(s.width, waveRows)
	height := func(i int) int { return (127 - smp.At(i)) * (c.height - 1) / 255 }
	for x := range c.width {
		from := x * smp.Size / c.width
		to := min(max(from+1, (x+1)*smp.Size/c.width), smp.Size-1)
		low := height(from)
		high := low
		for i := from; i <= to; i += 1 + (to-from)/pointsPerDot {
			h := height(i)
			low, high = max(low, h), min(high, h)
		}
		c.line(x, low, high)
	}
	c.draw(rows, 0, s.waveTop(), func(column int) color {
		if at := column * smp.Size / s.width; at >= smp.LoopStart && at < smp.LoopStart+smp.LoopLen {
			return green
		}
		return blue
	})
}
