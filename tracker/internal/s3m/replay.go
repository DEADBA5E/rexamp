package s3m

import "rextracker/internal/replay"

const (
	fpShift = 15
	fpOne   = 1 << fpShift
	fpMask  = fpOne - 1

	// ! Channels are mixed at twice the output rate and then filtered down.
	mixRate    = replay.SampleRate * 2
	overlap    = 64
	rampStep   = 256 * 2048 / replay.SampleRate
	topPeriod  = 29021
	maxVolume  = 64
	fullFade   = 32768
	maxTicks   = 2 * 60 * 60 * 50
	jamPanning = 128
	// ! A jammed note counts from the C that MOD calls C-0, which S3M calls C-2.
	jamOffset = 25
)

// ! Effects are numbered by their letter, so A is 1. The Sxy commands are fxSpecial+x.
const (
	fxSpeed = iota + 1
	fxJump
	fxBreak
	fxVolumeSlide
	fxPortaDown
	fxPortaUp
	fxTonePorta
	fxVibrato
	fxTremor
	fxArpeggio
	fxVibratoSlide
	fxTonePortaSlide
	_
	_
	fxOffset
	_
	fxRetrig
	fxTremolo
	fxExtended
	fxTempo
	fxFineVibrato
	fxGlobalVolume

	fxSpecial      = 0x40
	fxFineTune     = fxSpecial + 0x2
	fxVibratoWave  = fxSpecial + 0x3
	fxTremoloWave  = fxSpecial + 0x4
	fxPanning      = fxSpecial + 0x8
	fxPatternLoop  = fxSpecial + 0xb
	fxNoteCut      = fxSpecial + 0xc
	fxNoteDelay    = fxSpecial + 0xd
	fxPatternDelay = fxSpecial + 0xe
)

var exp2Table = [129]int{
	32768, 32946, 33125, 33305, 33486, 33667, 33850, 34034,
	34219, 34405, 34591, 34779, 34968, 35158, 35349, 35541,
	35734, 35928, 36123, 36319, 36516, 36715, 36914, 37114,
	37316, 37518, 37722, 37927, 38133, 38340, 38548, 38757,
	38968, 39180, 39392, 39606, 39821, 40037, 40255, 40473,
	40693, 40914, 41136, 41360, 41584, 41810, 42037, 42265,
	42495, 42726, 42958, 43191, 43425, 43661, 43898, 44137,
	44376, 44617, 44859, 45103, 45348, 45594, 45842, 46091,
	46341, 46593, 46846, 47100, 47356, 47613, 47871, 48131,
	48393, 48655, 48920, 49185, 49452, 49721, 49991, 50262,
	50535, 50810, 51085, 51363, 51642, 51922, 52204, 52488,
	52773, 53059, 53347, 53637, 53928, 54221, 54515, 54811,
	55109, 55408, 55709, 56012, 56316, 56622, 56929, 57238,
	57549, 57861, 58176, 58491, 58809, 59128, 59449, 59772,
	60097, 60423, 60751, 61081, 61413, 61746, 62081, 62419,
	62757, 63098, 63441, 63785, 64132, 64480, 64830, 65182,
	65536,
}

var sineTable = [32]int{
	0, 24, 49, 74, 97, 120, 141, 161, 180, 197, 212, 224, 235, 244, 250, 253,
	255, 253, 250, 244, 235, 224, 212, 197, 180, 161, 141, 120, 97, 74, 49, 24,
}

func exp2(x int) int {
	i := x & fpMask >> (fpShift - 7)
	c := exp2Table[i]
	y := (exp2Table[i+1]-c)*(x&(fpMask>>7))>>8 + c
	return y << fpShift >> (fpShift - x>>fpShift)
}

func log2(x int) int {
	y := 16 << fpShift
	for step := y; step > 0; step >>= 1 {
		if exp2(y-step) >= x {
			y -= step
		}
	}
	return y
}

type channel struct {
	note                                                   Note
	effect, param                                          int
	instrument, sample                                     *Instrument
	id, number, seed, loopRow                              int
	keyOn, mute                                            bool
	sampleOffset, idx, fra, freq, ampl                     int
	volume, panning, fade                                  int
	period, portaPeriod, retrigCount, fxCount              int
	portaUp, portaDown, tonePorta, offset, arpeggio, slide int
	retrigVolume, retrigTicks, tremorOn, tremorOff         int
	vibratoType, vibratoPhase, vibratoSpeed, vibratoDepth  int
	tremoloType, tremoloPhase, tremoloSpeed, tremoloDepth  int
	tremoloAdd, vibratoAdd, arpeggioAdd                    int
}

type Replayer struct {
	module                     *Module
	channels                   []channel
	jam                        channel
	globalVolume, speed, tempo int
	pos, breakPos              int
	row, nextRow, tick         int
	loopCount, loopChannel     int
	playing, loopPattern       bool
	played                     map[[2]int]bool
	repeated                   bool

	mix  []int
	ramp [overlap * 2]int
	rest []int
}

func New(m *Module) *Replayer {
	r := &Replayer{module: m, channels: make([]channel, m.Channels)}
	r.jam = r.silent()
	r.SetPosition(0, 0)
	return r
}

func (r *Replayer) silent() channel {
	none := &r.module.Instruments[0]
	return channel{instrument: none, sample: none}
}

func (r *Replayer) State() replay.State {
	return replay.State{Order: r.pos, Row: r.row, Speed: r.speed, Tempo: r.tempo, Playing: r.playing, LoopPattern: r.loopPattern}
}

func (r *Replayer) Play(order, row int) {
	r.SetPosition(order, row)
	r.playing = true
}

func (r *Replayer) Stop()                    { r.playing, r.jam = false, r.silent() }
func (r *Replayer) SetLoopPattern(loop bool) { r.loopPattern = loop }
func (r *Replayer) Mute(ch int, mute bool)   { r.channels[ch].mute = mute }

// Active is false once nothing can be heard.
func (r *Replayer) Active() bool {
	return r.playing || r.jam.sample.LoopLen > 1 || r.jam.idx < r.jam.sample.LoopStart
}

// Jam plays one note over the song.
func (r *Replayer) Jam(semitone, sample int) {
	r.jam = r.silent()
	r.jam.panning = jamPanning
	r.jam.note = Note{Key: uint8(semitone + jamOffset), Instrument: uint8(sample)}
	r.trigger(&r.jam)
	r.update(&r.jam)
}

func (r *Replayer) SetPosition(order, row int) {
	m := r.module
	if order < 0 || order >= len(m.Orders) {
		order = 0
	}
	r.pos, r.breakPos, r.nextRow, r.tick = order, order, row, 1
	r.globalVolume, r.speed, r.tempo = m.globalVolume, m.speed, m.tempo
	if r.speed == 0 {
		r.speed = 6
	}
	if r.tempo == 0 {
		r.tempo = 125
	}
	r.loopCount, r.loopChannel = -1, -1
	for i := range r.channels {
		mute := r.channels[i].mute
		r.channels[i] = r.silent()
		c := &r.channels[i]
		c.id, c.mute, c.panning, c.seed = i, mute, m.panning[i], (i+1)*0xABCDEF
	}
	r.advance()
}

func clampVolume(v int) int { return min(max(v, 0), maxVolume) }

func (r *Replayer) volumeSlide(c *channel) {
	up, down := c.slide>>4, c.slide&0xf
	switch {
	case down == 0xf && up > 0:
		if c.fxCount == 0 {
			c.volume += up
		}
	case up == 0xf && down > 0:
		if c.fxCount == 0 {
			c.volume -= down
		}
	case c.fxCount > 0 || r.module.fastSlides:
		c.volume += up - down
	}
	c.volume = clampVolume(c.volume)
}

// portaStep is how far a slide moves on this tick. Fine slides move once, on the row itself.
func (c *channel) portaStep(param int) int {
	switch first := c.fxCount == 0; {
	case param&0xf0 == 0xe0 && first:
		return param & 0xf
	case param&0xf0 == 0xf0 && first:
		return param & 0xf << 2
	case param&0xf0 < 0xe0 && !first:
		return param << 2
	}
	return 0
}

func (c *channel) slideUp() { c.period = max(c.period-c.portaStep(c.portaUp), 0) }

func (c *channel) slideDown() {
	if c.period > 0 {
		c.period = min(c.period+c.portaStep(c.portaDown), 65535)
	}
}

func (c *channel) slideToNote() {
	switch step := c.tonePorta << 2; {
	case c.period <= 0:
	case c.period < c.portaPeriod:
		c.period = min(c.period+step, c.portaPeriod)
	default:
		c.period = max(c.period-step, c.portaPeriod)
	}
}

func (c *channel) waveform(phase, kind int) int {
	switch kind & 3 {
	case 1:
		return 255 - (phase+0x20)&0x3f<<3
	case 2:
		if phase&0x20 > 0 {
			return 255
		}
		return -255
	case 3:
		amplitude := c.seed>>20 - 255
		c.seed = (c.seed*65 + 17) & 0x1FFFFFFF
		return amplitude
	}
	if phase&0x20 > 0 {
		return -sineTable[phase&0x1f]
	}
	return sineTable[phase&0x1f]
}

func (c *channel) vibrato() {
	shift := 5
	if c.effect == fxFineVibrato {
		shift = 7
	}
	c.vibratoAdd = c.waveform(c.vibratoPhase, c.vibratoType) * c.vibratoDepth >> shift
}

func (c *channel) tremolo() {
	c.tremoloAdd = c.waveform(c.tremoloPhase, c.tremoloType) * c.tremoloDepth >> 6
}

func (c *channel) tremor() {
	if c.retrigCount >= c.tremorOn {
		c.tremoloAdd = -maxVolume
	}
	if c.retrigCount >= c.tremorOn+c.tremorOff {
		c.tremoloAdd, c.retrigCount = 0, 0
	}
}

func (c *channel) retrig() {
	if c.retrigCount < c.retrigTicks {
		return
	}
	c.retrigCount, c.idx, c.fra = 0, 0, 0
	switch v := c.retrigVolume; v {
	case 1, 2, 3, 4, 5:
		c.volume -= 1 << (v - 1)
	case 6:
		c.volume = c.volume * 2 / 3
	case 7:
		c.volume >>= 1
	case 9, 10, 11, 12, 13:
		c.volume += 1 << (v - 9)
	case 14:
		c.volume = c.volume * 3 / 2
	case 15:
		c.volume <<= 1
	}
	c.volume = clampVolume(c.volume)
}

func (r *Replayer) trigger(c *channel) {
	if n := int(c.note.Instrument); n > 0 && n < len(r.module.Instruments) {
		c.instrument, c.number = &r.module.Instruments[n], n
		c.volume = min(c.instrument.Volume, maxVolume)
		// ! As on the Amiga, a new instrument without a note takes over a looped sample.
		if c.period > 0 && c.instrument.LoopLen > 1 {
			c.sample = c.instrument
		}
		c.sampleOffset, c.fade, c.keyOn = 0, fullFade, true
	}
	if c.effect == fxOffset {
		remember(&c.offset, c.param)
		c.sampleOffset = c.offset << 8
	}
	if c.note.Volume > 0 {
		c.volume = int(c.note.Volume) - 1
	}
	switch key := int(c.note.Key); {
	case key == 0:
	case key > 96:
		c.keyOn = false
	default:
		c.start(key)
	}
}

func (c *channel) start(key int) {
	porta := c.effect == fxTonePorta || c.effect == fxTonePortaSlide
	if !porta {
		c.sample = c.instrument
	}
	fine := c.sample.fineTune
	if c.effect == fxFineTune {
		fine = c.param&0xf<<4 - 128
	}
	key = min(max(key+c.sample.relNote, 1), 120)
	c.portaPeriod = topPeriod * exp2((key<<6+fine>>1)<<fpShift/-768) >> fpShift
	if porta {
		return
	}
	c.period, c.idx, c.fra, c.retrigCount = c.portaPeriod, c.sampleOffset, 0, 0
	if c.vibratoType < 4 {
		c.vibratoPhase = 0
	}
	if c.tremoloType < 4 {
		c.tremoloPhase = 0
	}
}

// remember keeps an effect's last parameter, because 0 means to use it again.
func remember(last *int, param int) {
	if param > 0 {
		*last = param
	}
}

func nibbles(param int, high, low *int) {
	remember(high, param>>4)
	remember(low, param&0xf)
}

// update works out the pitch and loudness of a channel.
func (r *Replayer) update(c *channel) {
	period := min(c.period+c.vibratoAdd, topPeriod) << fpShift / exp2(c.arpeggioAdd<<fpShift/12)
	if period < 28 {
		period = topPeriod
	}
	c.freq = middleRate * 1712 / period
	if !c.keyOn {
		c.ampl = 0
		return
	}
	volume := clampVolume(c.volume+c.tremoloAdd) * r.module.gain * fpOne >> 13
	c.ampl = volume * c.fade >> 15 * r.globalVolume * maxVolume >> 12
}

func (r *Replayer) channelRow(c *channel, n Note) {
	c.note, c.effect, c.param = n, int(n.Effect), int(n.Param)
	if c.effect == fxExtended {
		c.effect, c.param = fxSpecial|c.param>>4, c.param&0xf
	}
	c.retrigCount++
	c.vibratoAdd, c.tremoloAdd, c.arpeggioAdd, c.fxCount = 0, 0, 0, 0
	delayed := c.effect == fxNoteDelay && c.param > 0
	if !delayed {
		r.trigger(c)
	}
	switch c.effect {
	case fxPortaUp:
		remember(&c.portaUp, c.param)
		c.slideUp()
	case fxPortaDown:
		remember(&c.portaDown, c.param)
		c.slideDown()
	case fxTonePorta:
		remember(&c.tonePorta, c.param)
	case fxVibrato, fxFineVibrato:
		nibbles(c.param, &c.vibratoSpeed, &c.vibratoDepth)
		c.vibrato()
	case fxVolumeSlide, fxTonePortaSlide:
		remember(&c.slide, c.param)
		r.volumeSlide(c)
	case fxVibratoSlide:
		remember(&c.slide, c.param)
		c.vibrato()
		r.volumeSlide(c)
	case fxTremolo:
		nibbles(c.param, &c.tremoloSpeed, &c.tremoloDepth)
		c.tremolo()
	case fxGlobalVolume:
		r.globalVolume = min(c.param, maxVolume)
	case fxRetrig:
		nibbles(c.param, &c.retrigVolume, &c.retrigTicks)
		c.retrig()
	case fxTremor:
		nibbles(c.param, &c.tremorOn, &c.tremorOff)
		c.tremor()
	case fxArpeggio:
		remember(&c.arpeggio, c.param)
	case fxVibratoWave:
		if c.param < 8 {
			c.vibratoType = c.param
		}
	case fxTremoloWave:
		if c.param < 8 {
			c.tremoloType = c.param
		}
	case fxNoteCut:
		if c.param == 0 {
			c.volume = 0
		}
	case fxPanning:
		c.panning = c.param * 17
	}
	r.update(c)
}

func (r *Replayer) channelTick(c *channel) {
	c.vibratoAdd = 0
	c.fxCount++
	c.retrigCount++
	switch c.effect {
	case fxPortaUp:
		c.slideUp()
	case fxPortaDown:
		c.slideDown()
	case fxTonePorta:
		c.slideToNote()
	case fxVibrato, fxFineVibrato:
		c.vibratoPhase += c.vibratoSpeed
		c.vibrato()
	case fxTonePortaSlide:
		c.slideToNote()
		r.volumeSlide(c)
	case fxVibratoSlide:
		c.vibratoPhase += c.vibratoSpeed
		c.vibrato()
		r.volumeSlide(c)
	case fxTremolo:
		c.tremoloPhase += c.tremoloSpeed
		c.tremolo()
	case fxVolumeSlide:
		r.volumeSlide(c)
	case fxRetrig:
		c.retrig()
	case fxTremor:
		c.tremor()
	case fxNoteCut:
		if c.param == c.fxCount {
			c.volume = 0
		}
	case fxNoteDelay:
		if c.param == c.fxCount {
			r.trigger(c)
		}
	case fxArpeggio:
		c.fxCount %= 3
		c.arpeggioAdd = [3]int{0, c.arpeggio >> 4, c.arpeggio & 0xf}[c.fxCount]
	}
	r.update(c)
}

// enter moves to the order that is due, skipping markers.
func (r *Replayer) enter() {
	if r.loopPattern {
		r.breakPos = r.pos
	}
	if r.breakPos >= len(r.module.Orders) {
		r.breakPos, r.nextRow = 0, 0
	}
	for r.module.Pattern(r.breakPos) < 0 {
		r.breakPos++
		if r.breakPos >= len(r.module.Orders) {
			r.breakPos, r.nextRow = 0, 0
		}
	}
	r.pos, r.breakPos = r.breakPos, -1
	for i := range r.channels {
		r.channels[i].loopRow = 0
	}
}

func (r *Replayer) sequenceRow() {
	if r.nextRow < 0 {
		r.breakPos, r.nextRow = r.pos+1, 0
	}
	if r.breakPos >= 0 {
		r.enter()
	}
	r.row = r.nextRow
	if r.row >= Rows {
		r.row = 0
	}
	if r.played != nil && r.loopCount < 0 {
		at := [2]int{r.pos, r.row}
		r.repeated = r.repeated || r.played[at]
		r.played[at] = true
	}
	r.nextRow = r.row + 1
	if r.nextRow >= Rows {
		r.nextRow = -1
	}
	for i := range r.channels {
		c := &r.channels[i]
		r.channelRow(c, r.module.Note(r.pos, r.row, i))
		r.songEffect(c)
	}
}

func (r *Replayer) songEffect(c *channel) {
	switch param := c.param; c.effect {
	case fxSpeed:
		if param > 0 {
			r.tick, r.speed = param, param
		}
	case fxTempo:
		if param > 32 {
			r.tempo = param
		}
	case fxJump:
		if r.loopCount < 0 {
			r.breakPos, r.nextRow = param, 0
		}
	case fxBreak:
		if r.loopCount < 0 {
			if r.breakPos < 0 {
				r.breakPos = r.pos + 1
			}
			r.nextRow = param>>4*10 + param&0xf
		}
	case fxPatternLoop:
		r.patternLoop(c, param)
	case fxPatternDelay:
		r.tick = r.speed + r.speed*param
	}
}

func (r *Replayer) patternLoop(c *channel, count int) {
	if count == 0 {
		c.loopRow = r.row
	}
	if c.loopRow >= r.row || r.breakPos >= 0 {
		return
	}
	if r.loopCount < 0 {
		r.loopCount, r.loopChannel = count, c.id
	}
	if r.loopChannel != c.id {
		return
	}
	if r.loopCount == 0 {
		c.loopRow = r.row + 1
	} else {
		r.nextRow = c.loopRow
	}
	r.loopCount--
}

func (r *Replayer) advance() {
	r.tick--
	if r.tick <= 0 {
		r.tick = r.speed
		r.sequenceRow()
		return
	}
	for i := range r.channels {
		r.channelTick(&r.channels[i])
	}
}

func (r *Replayer) tickLen() int { return replay.SampleRate * 5 / (r.tempo * 2) }

func (c *channel) step() int { return c.freq << (fpShift - 3) / (mixRate >> 3) }

// ! resample adds to out without moving the channel, because each tick overlaps the next one.
func (c *channel) resample(out []int) {
	if c.ampl <= 0 || c.mute {
		return
	}
	left, right := c.ampl*(255-c.panning)>>8, c.ampl*c.panning>>8
	idx, fra, step, s := c.idx, c.fra, c.step(), c.sample
	end := s.LoopStart + s.LoopLen
	for i := 0; i < len(out); i += 2 {
		if idx >= end {
			if s.LoopLen <= 1 {
				return
			}
			idx = s.LoopStart + (idx-s.LoopStart)%s.LoopLen
		}
		v := int(s.Data[idx])
		v += (int(s.Data[idx+1]) - v) * fra >> fpShift
		out[i] += v * left >> fpShift
		out[i+1] += v * right >> fpShift
		fra += step
		idx += fra >> fpShift
		fra &= fpMask
	}
}

func (c *channel) skip(count int) {
	c.fra += c.step() * count
	c.idx += c.fra >> fpShift
	c.fra &= fpMask
	if s := c.sample; c.idx > s.LoopStart {
		if s.LoopLen > 1 {
			c.idx = s.LoopStart + (c.idx-s.LoopStart)%s.LoopLen
		} else {
			c.idx = s.LoopStart
		}
	}
}

// render mixes one tick and moves the song on.
func (r *Replayer) render() []int {
	length := r.tickLen()
	size := (length + overlap + 1) * 4
	if len(r.mix) < size {
		r.mix = make([]int, size)
	}
	mix := r.mix[:size]
	clear(mix)
	if r.playing {
		for i := range r.channels {
			r.channels[i].resample(mix)
			r.channels[i].skip(length * 2)
		}
	}
	r.jam.resample(mix)
	r.jam.skip(length * 2)

	for i := range (length + overlap) * 2 {
		at := i/2*4 + i%2
		mix[i] = mix[at]>>2 + mix[at+2]>>1 + mix[at+4]>>2
	}
	for i, level := 0, 0; level < 256; i, level = i+2, level+rampStep {
		mix[i] = (mix[i]*level + r.ramp[i]*(256-level)) >> 8
		mix[i+1] = (mix[i+1]*level + r.ramp[i+1]*(256-level)) >> 8
	}
	copy(r.ramp[:], mix[length*2:])
	if r.playing {
		r.advance()
	}
	return mix[:length*2]
}

// Mix fills buf with interleaved stereo.
func (r *Replayer) Mix(buf []int16) {
	for i := range buf {
		if len(r.rest) == 0 {
			r.rest = r.render()
		}
		buf[i] = int16(min(max(r.rest[0], -32768), 32767))
		r.rest = r.rest[1:]
	}
}

// Frames returns the length of the song, up to where it first repeats.
func Frames(m *Module) int {
	r := New(m)
	r.played = map[[2]int]bool{}
	r.SetPosition(0, 0)
	total := 0
	for range maxTicks {
		total += r.tickLen()
		if r.advance(); r.repeated {
			break
		}
	}
	return total
}

// Scope fills out with what a channel is about to play, from -128*4 to 127*4, and reports its volume from 0 to 64 and its last sample.
func (r *Replayer) Scope(ch int, out []int) (volume, sample int) {
	clear(out)
	c := r.channels[ch]
	s := c.sample
	end := s.LoopStart + s.LoopLen
	if !r.playing || c.mute || !c.keyOn || c.idx >= end && s.LoopLen <= 1 {
		return 0, c.number
	}
	volume = clampVolume(c.volume+c.tremoloAdd) * r.globalVolume / maxVolume
	const stride = 8
	idx, fra := c.idx, c.fra
	for i := range out {
		if idx >= end {
			if s.LoopLen <= 1 {
				break
			}
			idx = s.LoopStart + (idx-s.LoopStart)%s.LoopLen
		}
		out[i] = int(s.Data[idx]) * volume / maxVolume >> 6
		fra += c.step() * stride
		idx += fra >> fpShift
		fra &= fpMask
	}
	return volume, c.number
}
