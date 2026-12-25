// Package replay plays ProTracker modules.
//
// It is a Go port of Micromod by Martin Cameron, whose licence is in
// LICENSE.micromod. Its output matches the C version sample for sample.
package replay

import "rextracker/internal/mod"

const (
	SampleRate = 44100

	fpShift = 14
	fpOne   = 1 << fpShift

	initialSpeed = 6
	initialTempo = 125
	maxTicks     = 2 * 60 * 60 * 50
)

// ! Effect numbers above 0xf are the Exy commands. Arpeggio takes 0xe, which Exy leaves free.
const (
	fxArpeggio = 0xe
	fxExtended = 0x10
)

type note struct{ key, instrument, effect, param int }

type instrument struct {
	volume, fineTune      int
	loopStart, loopLength int
	data                  []byte
}

type channel struct {
	note                                                  note
	period, portaPeriod                                   int
	sampleOffset, sampleIdx, step                         int
	volume, panning, fineTune, ampl                       int
	id, instrument, assigned, portaSpeed, plRow, fxCount  int
	vibratoType, vibratoPhase, vibratoSpeed, vibratoDepth int
	tremoloType, tremoloPhase, tremoloSpeed, tremoloDepth int
	tremoloAdd, vibratoAdd, arpeggioAdd                   int
	mute                                                  bool
}

var fineTuning = [16]int{
	4340, 4308, 4277, 4247, 4216, 4186, 4156, 4126,
	4096, 4067, 4037, 4008, 3979, 3951, 3922, 3894,
}

var arpTuning = [16]int{
	4096, 3866, 3649, 3444, 3251, 3069, 2896, 2734,
	2580, 2435, 2299, 2170, 2048, 1933, 1825, 1722,
}

var sineTable = [32]int{
	0, 24, 49, 74, 97, 120, 141, 161, 180, 197, 212, 224, 235, 244, 250, 253,
	255, 253, 250, 244, 235, 224, 212, 197, 180, 161, 141, 120, 97, 74, 49, 24,
}

type Replayer struct {
	song                     *mod.Song
	instruments              [mod.NumSamples + 1]instrument
	channels                 [mod.MaxChannels]channel
	jam                      channel
	gain, c2Rate             int
	tempo, tickLen, tickOff  int
	pos, breakPos            int
	row, nextRow             int
	tick, speed              int
	plCount, plChannel, seed int
	playing, loopPattern     bool
	mix                      []int32
}

func New(song *mod.Song) *Replayer {
	r := &Replayer{}
	r.SetSong(song)
	r.SetPosition(0, 0)
	return r
}

// SetSong swaps in an edited song without disturbing what is playing.
func (r *Replayer) SetSong(song *mod.Song) {
	r.song = song
	for i := range song.Samples {
		smp := &song.Samples[i]
		start, length := Loop(smp)
		fine := int(smp.Finetune & 0xf)
		r.instruments[i+1] = instrument{
			volume: min(int(smp.Volume&0x7f), mod.MaxVolume), fineTune: fine&7 - fine&8 + 8,
			loopStart: start << fpShift, loopLength: length << fpShift, data: smp.Data,
		}
	}
	r.gain, r.c2Rate = 64, 8287
	if song.Channels > 4 {
		r.gain, r.c2Rate = 32, 8363
	}
}

// Loop returns a sample's loop as it is played. A sample without one has length 0 and starts at its end.
func Loop(smp *mod.Sample) (start, length int) {
	start, length = smp.LoopStart, smp.LoopLen
	if start+length > len(smp.Data) {
		// ! Some old modules have loop start in bytes.
		if start/2+length <= len(smp.Data) {
			start /= 2
		} else {
			length = len(smp.Data) - start
		}
	}
	if length < 4 {
		return len(smp.Data), 0
	}
	return start, length
}

type State struct {
	Order, Row   int
	Speed, Tempo int
	Playing      bool
	LoopPattern  bool
}

func (r *Replayer) State() State {
	return State{Order: r.pos, Row: r.row, Speed: r.speed, Tempo: r.tempo, Playing: r.playing, LoopPattern: r.loopPattern}
}

func (r *Replayer) Play(order, row int) {
	r.SetPosition(order, row)
	r.playing = true
}

func (r *Replayer) Stop()                    { r.playing, r.jam = false, channel{} }
func (r *Replayer) SetLoopPattern(loop bool) { r.loopPattern = loop }
func (r *Replayer) Mute(ch int, mute bool)   { r.channels[ch].mute = mute }

// Active is false once nothing can be heard.
func (r *Replayer) Active() bool {
	ins := &r.instruments[r.jam.instrument]
	return r.playing || r.jam.instrument > 0 && (ins.loopLength > 0 || r.jam.sampleIdx < ins.loopStart)
}

// Jam plays one note over the song, counted in semitones from C-0.
func (r *Replayer) Jam(semitone, sample int) {
	period := mod.Period(semitone)
	r.jam = channel{panning: 64, note: note{key: int(period), instrument: sample}}
	r.trigger(&r.jam)
	r.updateFrequency(&r.jam)
}

func (r *Replayer) SetPosition(order, row int) {
	if order < 0 || order >= r.song.Length {
		order = 0
	}
	r.pos, r.breakPos, r.nextRow = order, order, row
	r.tick, r.speed = 1, initialSpeed
	r.setTempo(initialTempo)
	r.plCount, r.plChannel, r.seed = -1, -1, 0xABCDEF
	for i := range r.channels {
		c := &r.channels[i]
		c.id, c.instrument, c.assigned, c.volume, c.panning = i, 0, 0, 0, 0
		if i&3 == 1 || i&3 == 2 {
			c.panning = 127
		}
	}
	r.sequenceTick()
	r.tickOff = 0
}

func (r *Replayer) setTempo(tempo int) {
	r.tempo = tempo
	r.tickLen = (SampleRate<<1 + SampleRate>>1) / tempo
}

func (r *Replayer) updateFrequency(c *channel) {
	period := (c.period + c.vibratoAdd) * arpTuning[c.arpeggioAdd] >> 11
	period = period>>1 + period&1
	if period < 14 {
		period = 6848
	}
	c.step = (r.c2Rate * 428 / period << fpShift) / SampleRate
	c.ampl = min(max(c.volume+c.tremoloAdd, 0), mod.MaxVolume) * r.gain >> 5
}

func (c *channel) tonePortamento() {
	if c.period < c.portaPeriod {
		c.period = min(c.period+c.portaSpeed, c.portaPeriod)
	} else {
		c.period = max(c.period-c.portaSpeed, c.portaPeriod)
	}
}

func (c *channel) slideVolume(by int)  { c.volume = min(max(c.volume+by, 0), mod.MaxVolume) }
func (c *channel) slidePeriod(by int)  { c.period = min(max(c.period+by, 0), 65535) }
func (c *channel) volumeSlide(arg int) { c.slideVolume(arg>>4 - arg&0xf) }

func (r *Replayer) waveform(phase, kind int) int {
	switch kind & 3 {
	case 0:
		if phase&0x20 > 0 {
			return -sineTable[phase&0x1f]
		}
		return sineTable[phase&0x1f]
	case 1:
		return 255 - (phase+0x20)&0x3f<<3
	case 2:
		return 255 - phase&0x20<<4
	}
	amplitude := r.seed>>20 - 255
	r.seed = (r.seed*65 + 17) & 0x1FFFFFFF
	return amplitude
}

func (r *Replayer) vibrato(c *channel) {
	c.vibratoAdd = r.waveform(c.vibratoPhase, c.vibratoType) * c.vibratoDepth >> 7
}

func (r *Replayer) tremolo(c *channel) {
	c.tremoloAdd = r.waveform(c.tremoloPhase, c.tremoloType) * c.tremoloDepth >> 6
}

func (r *Replayer) trigger(c *channel) {
	if n := c.note.instrument; n > 0 && n < len(r.instruments) {
		ins := &r.instruments[n]
		c.assigned, c.sampleOffset, c.fineTune, c.volume = n, 0, ins.fineTune, ins.volume
		if ins.loopLength > 0 && c.instrument > 0 {
			c.instrument = n
		}
	}
	switch c.note.effect {
	case 0x9:
		c.sampleOffset = c.note.param << 8
	case 0x15:
		c.fineTune = c.note.param
	}
	if c.note.key == 0 {
		return
	}
	period := c.note.key * fineTuning[c.fineTune&0xf] >> 11
	c.portaPeriod = period>>1 + period&1
	if c.note.effect == 0x3 || c.note.effect == 0x5 {
		return
	}
	c.instrument, c.period, c.sampleIdx = c.assigned, c.portaPeriod, c.sampleOffset<<fpShift
	if c.vibratoType < 4 {
		c.vibratoPhase = 0
	}
	if c.tremoloType < 4 {
		c.tremoloPhase = 0
	}
}

func nibbles(param int, high, low *int) {
	if param&0xf0 > 0 {
		*high = param >> 4
	}
	if param&0xf > 0 {
		*low = param & 0xf
	}
}

func (r *Replayer) channelRow(c *channel) {
	param := c.note.param
	c.vibratoAdd, c.tremoloAdd, c.arpeggioAdd, c.fxCount = 0, 0, 0, 0
	delayed := c.note.effect == 0x1d && param > 0
	if !delayed {
		r.trigger(c)
	}
	switch c.note.effect {
	case 0x3:
		if param > 0 {
			c.portaSpeed = param
		}
	case 0x4:
		nibbles(param, &c.vibratoSpeed, &c.vibratoDepth)
		r.vibrato(c)
	case 0x6:
		r.vibrato(c)
	case 0x7:
		nibbles(param, &c.tremoloSpeed, &c.tremoloDepth)
		r.tremolo(c)
	case 0x8:
		if r.song.Channels != 4 {
			c.panning = min(param, 127)
		}
	case 0xb:
		if r.plCount < 0 {
			r.breakPos, r.nextRow = param, 0
		}
	case 0xc:
		c.volume = min(param, mod.MaxVolume)
	case 0xd:
		if r.plCount < 0 {
			if r.breakPos < 0 {
				r.breakPos = r.pos + 1
			}
			r.nextRow = param>>4*10 + param&0xf
			if r.nextRow >= mod.Rows {
				r.nextRow = 0
			}
		}
	case 0xf:
		if param >= 32 {
			r.setTempo(param)
		} else if param > 0 {
			r.tick, r.speed = param, param
		}
	case 0x11:
		c.slidePeriod(-param)
	case 0x12:
		c.slidePeriod(param)
	case 0x14:
		if param < 8 {
			c.vibratoType = param
		}
	case 0x16:
		r.patternLoop(c, param)
	case 0x17:
		if param < 8 {
			c.tremoloType = param
		}
	case 0x1a:
		c.slideVolume(param)
	case 0x1b:
		c.slideVolume(-param)
	case 0x1c:
		if param == 0 {
			c.volume = 0
		}
	case 0x1e:
		r.tick = r.speed + r.speed*param
	}
	r.updateFrequency(c)
}

func (r *Replayer) patternLoop(c *channel, count int) {
	if count == 0 {
		c.plRow = r.row
	}
	if c.plRow >= r.row || r.breakPos >= 0 {
		return
	}
	if r.plCount < 0 {
		r.plCount, r.plChannel = count, c.id
	}
	if r.plChannel != c.id {
		return
	}
	if r.plCount == 0 {
		c.plRow = r.row + 1
	} else {
		r.nextRow = c.plRow
	}
	r.plCount--
}

func (r *Replayer) channelTick(c *channel) {
	param := c.note.param
	c.fxCount++
	switch c.note.effect {
	case 0:
		return
	case 0x1:
		c.slidePeriod(-param)
	case 0x2:
		c.slidePeriod(param)
	case 0x3:
		c.tonePortamento()
	case 0x4:
		c.vibratoPhase += c.vibratoSpeed
		r.vibrato(c)
	case 0x5:
		c.tonePortamento()
		c.volumeSlide(param)
	case 0x6:
		c.vibratoPhase += c.vibratoSpeed
		r.vibrato(c)
		c.volumeSlide(param)
	case 0x7:
		c.tremoloPhase += c.tremoloSpeed
		r.tremolo(c)
	case 0xa:
		c.volumeSlide(param)
	case fxArpeggio:
		c.fxCount %= 3
		c.arpeggioAdd = [3]int{0, param >> 4, param & 0xf}[c.fxCount]
	case 0x19:
		if c.fxCount >= param {
			c.fxCount, c.sampleIdx = 0, 0
		}
	case 0x1c:
		if param == c.fxCount {
			c.volume = 0
		}
	case 0x1d:
		if param == c.fxCount {
			r.trigger(c)
		}
	}
	r.updateFrequency(c)
}

func (r *Replayer) sequenceRow() (ended bool) {
	if r.nextRow < 0 {
		r.breakPos, r.nextRow = r.pos+1, 0
	}
	if r.breakPos >= 0 {
		if r.loopPattern {
			r.breakPos = r.pos
		}
		if r.breakPos >= r.song.Length {
			r.breakPos, r.nextRow = 0, 0
		}
		ended = r.breakPos <= r.pos
		r.pos = r.breakPos
		for i := range r.channels {
			r.channels[i].plRow = 0
		}
		r.breakPos = -1
	}
	r.row = r.nextRow
	r.nextRow++
	if r.nextRow >= mod.Rows {
		r.nextRow = -1
	}
	for i := range r.song.Channels {
		c := &r.channels[i]
		c.note = note{}
		if cell := r.song.Cell(r.pos, r.row, i); cell != nil {
			c.note = note{key: int(cell.Period), instrument: int(cell.Sample & 0x1f), effect: int(cell.Effect), param: int(cell.Param)}
		}
		switch {
		case c.note.effect == 0xe:
			c.note.effect, c.note.param = fxExtended|c.note.param>>4, c.note.param&0xf
		case c.note.effect == 0 && c.note.param > 0:
			c.note.effect = fxArpeggio
		}
		r.channelRow(c)
	}
	return ended
}

func (r *Replayer) sequenceTick() (ended bool) {
	r.tick--
	if r.tick <= 0 {
		r.tick = r.speed
		return r.sequenceRow()
	}
	for i := range r.song.Channels {
		r.channelTick(&r.channels[i])
	}
	return false
}

// ! resample adds interleaved stereo to out.
func (r *Replayer) resample(c *channel, out []int32) {
	ins := &r.instruments[c.instrument]
	idx, step, end := c.sampleIdx, c.step, ins.loopStart+ins.loopLength
	ampl := c.ampl
	if c.mute {
		ampl = 0
	}
	left, right := ampl*(127-c.panning)>>5, ampl*c.panning>>5
	if c.panning == 0 {
		left = ampl << 2
	} else if c.panning == 127 {
		right = ampl << 2
	}
	for i := 0; i < len(out); {
		if idx >= end {
			if ins.loopLength <= fpOne {
				idx = end
				break
			}
			idx = ins.loopStart + (idx-ins.loopStart)%ins.loopLength
		}
		stop := idx + (len(out)-i)/2*step
		if ampl == 0 {
			idx = stop
			break
		}
		for stop = min(stop, end); idx < stop; idx += step {
			s := int(int8(ins.data[idx>>fpShift]))
			out[i] += int32(s * left >> 2)
			out[i+1] += int32(s * right >> 2)
			i += 2
		}
	}
	c.sampleIdx = idx
}

// Mix fills buf with interleaved stereo.
func (r *Replayer) Mix(buf []int16) {
	if len(r.mix) < len(buf) {
		r.mix = make([]int32, len(buf))
	}
	mix := r.mix[:len(buf)]
	clear(mix)
	for rest := mix; r.playing && len(rest) > 0; {
		n := min((r.tickLen-r.tickOff)*2, len(rest))
		for i := range r.song.Channels {
			r.resample(&r.channels[i], rest[:n])
		}
		r.tickOff += n / 2
		if r.tickOff == r.tickLen {
			r.sequenceTick()
			r.tickOff = 0
		}
		rest = rest[n:]
	}
	if r.jam.instrument > 0 {
		r.resample(&r.jam, mix)
	}
	for i, v := range mix {
		buf[i] = int16(min(max(v, -32768), 32767))
	}
}

// Frames returns the length of the song, up to where it ends or first repeats.
func Frames(song *mod.Song) int {
	r := New(song)
	total := 0
	for range maxTicks {
		total += r.tickLen
		if r.sequenceTick() {
			break
		}
	}
	return total
}

// Scope fills out with what a channel is about to play, from -128*4 to 127*4, and reports its volume from 0 to 64 and its last sample.
func (r *Replayer) Scope(ch int, out []int) (volume, sample int) {
	clear(out)
	c := r.channels[ch]
	if !r.playing || c.mute {
		return 0, c.instrument
	}
	ins := &r.instruments[c.instrument]
	idx, end := c.sampleIdx, ins.loopStart+ins.loopLength
	if idx >= end && ins.loopLength <= fpOne {
		return 0, c.instrument
	}
	const stride = 4
	for i := range out {
		if idx >= end {
			if ins.loopLength <= fpOne {
				break
			}
			idx = ins.loopStart + (idx-ins.loopStart)%ins.loopLength
		}
		out[i] = int(int8(ins.data[idx>>fpShift])) * c.ampl * 4 / (2 * r.gain)
		idx += c.step * stride
	}
	return c.ampl * 32 / r.gain, c.instrument
}
