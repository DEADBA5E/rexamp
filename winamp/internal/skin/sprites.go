package skin

import "image"

// Sprite is a part of a bitmap.
type Sprite struct {
	File string
	image.Rectangle
}

func sprite(file string, x, y, w, h int) Sprite {
	return Sprite{file, image.Rect(x, y, x+w, y+h)}
}

// ! The coordinates are those of the classic skin format, as Winamp 2 draws it.
var (
	MainSize = image.Pt(275, 116)

	MainBackground = sprite("main", 0, 0, 275, 116)
	// Screen is the display of the clock and the visualization, which main.bmp leaves empty.
	Screen      = sprite("main", 24, 26, 76, 33)
	Title       = sprite("titlebar", 27, 0, 275, 14)
	TitleDimmed = sprite("titlebar", 27, 15, 275, 14)
	Clutterbar  = sprite("titlebar", 304, 0, 8, 43)

	Playing = sprite("playpaus", 0, 0, 9, 9)
	Paused  = sprite("playpaus", 9, 0, 9, 9)
	Stopped = sprite("playpaus", 18, 0, 9, 9)
	Working = sprite("playpaus", 39, 0, 3, 9)

	StereoOn  = sprite("monoster", 0, 0, 29, 12)
	StereoOff = sprite("monoster", 0, 12, 29, 12)
	MonoOn    = sprite("monoster", 29, 0, 27, 12)
	MonoOff   = sprite("monoster", 29, 12, 27, 12)

	PositionBar      = sprite("posbar", 0, 0, 248, 10)
	PositionThumb    = sprite("posbar", 248, 0, 29, 10)
	PositionThumbHit = sprite("posbar", 278, 0, 29, 10)

	VolumeThumb     = sprite("volume", 15, 422, 14, 11)
	VolumeThumbHit  = sprite("volume", 0, 422, 14, 11)
	BalanceThumb    = sprite("balance", 15, 422, 14, 11)
	BalanceThumbHit = sprite("balance", 0, 422, 14, 11)

	Buttons = sprite("cbuttons", 0, 0, 136, 18)
	// Transport is previous, play, pause, stop, next and eject. The pushed ones are below them.
	Transport = []Sprite{
		sprite("cbuttons", 0, 0, 23, 18), sprite("cbuttons", 23, 0, 23, 18), sprite("cbuttons", 46, 0, 23, 18),
		sprite("cbuttons", 69, 0, 23, 18), sprite("cbuttons", 92, 0, 22, 18), sprite("cbuttons", 114, 0, 22, 16),
	}

	RepeatOff  = sprite("shufrep", 0, 0, 28, 15)
	RepeatOn   = sprite("shufrep", 0, 30, 28, 15)
	ShuffleOff = sprite("shufrep", 28, 0, 47, 15)
	ShuffleOn  = sprite("shufrep", 28, 30, 47, 15)
	EQButton   = sprite("shufrep", 0, 61, 23, 12)
	EQButtonOn = sprite("shufrep", 0, 73, 23, 12)
	PLButton   = sprite("shufrep", 23, 61, 23, 12)
	PLButtonOn = sprite("shufrep", 23, 73, 23, 12)

	Digits = sprite("numbers", 0, 0, 90, 13)
	Font   = sprite("text", 0, 0, 155, 18)
)

// Pushed is a transport button while it is held down.
func Pushed(s Sprite) Sprite {
	h := s.Dy()
	return Sprite{s.File, s.Rectangle.Add(image.Pt(0, h))}
}

// Digit is a time digit from 0 to 9, 10 for none and 11 for minus, which only nums_ex.bmp has.
func Digit(file string, n int) Sprite { return sprite(file, n*9, 0, 9, 13) }

// VolumeBar is one of the 28 backgrounds of the volume slider, from quiet to loud.
func VolumeBar(n int) Sprite { return sprite("volume", 0, n*15, 68, 13) }

// BalanceBar is one of the 28 backgrounds of the balance slider, from the middle to a side.
func BalanceBar(n int) Sprite { return sprite("balance", 9, n*15, 38, 13) }

// Where the parts go in the main window.
var (
	AtTitle      = image.Pt(0, 0)
	AtClutterbar = image.Pt(10, 22)
	AtState      = image.Pt(26, 28)
	AtWorking    = image.Pt(24, 28)
	// AtMinus is the minus of nums_ex.bmp. numbers.bmp has none, so a line from its 2 stands in, at AtMinusLine.
	AtMinus     = image.Pt(36, 26)
	AtMinusLine = image.Pt(40, 32)
	MinusLine   = sprite("numbers", 20, 6, 5, 1)
	AtDigits    = []image.Point{{48, 26}, {60, 26}, {78, 26}, {90, 26}}
	Vis         = image.Rect(24, 43, 24+76, 43+16)
	TitleText   = image.Rect(111, 27, 111+154, 27+6)
	Kbps        = image.Rect(111, 43, 111+15, 43+6)
	KHz         = image.Rect(156, 43, 156+10, 43+6)
	AtMono      = image.Pt(212, 41)
	AtStereo    = image.Pt(239, 41)
	Volume      = image.Rect(107, 57, 107+68, 57+13)
	Balance     = image.Rect(177, 57, 177+38, 57+13)
	AtEQButton  = image.Pt(219, 58)
	AtPLButton  = image.Pt(242, 58)
	Position    = image.Rect(16, 72, 16+248, 72+10)
	// AtTransport is where each button of Transport goes.
	AtTransport = []image.Point{{16, 88}, {39, 88}, {62, 88}, {85, 88}, {108, 88}, {136, 89}}
	AtShuffle   = image.Pt(164, 89)
	AtRepeat    = image.Pt(210, 89)

	// MainCovered is the parts of main.bmp that its displays leave empty and that other bitmaps draw over.
	MainCovered = []image.Rectangle{
		image.Rect(0, 0, 275, 14), image.Rect(10, 22, 18, 65), Screen.Rectangle, TitleText, Kbps, KHz,
		image.Rect(212, 41, 268, 53), Volume, Balance, image.Rect(219, 58, 265, 70), Position,
		image.Rect(16, 88, 130, 106), image.Rect(136, 89, 158, 105), image.Rect(164, 89, 238, 104),
	}
)

// The equalizer window.
var (
	EQBackground  = sprite("eqmain", 0, 0, 275, 116)
	EQTitle       = sprite("eqmain", 0, 134, 275, 14)
	EQThumb       = sprite("eqmain", 0, 164, 11, 11)
	EQThumbHit    = sprite("eqmain", 0, 176, 11, 11)
	EQOn          = sprite("eqmain", 69, 119, 26, 12)
	EQOff         = sprite("eqmain", 10, 119, 26, 12)
	EQAuto        = sprite("eqmain", 36, 119, 32, 12)
	EQPresets     = sprite("eqmain", 224, 164, 44, 12)
	EQGraph       = sprite("eqmain", 0, 294, 113, 19)
	EQGraphColors = sprite("eqmain", 115, 294, 1, 19)
	EQPreampLine  = sprite("eqmain", 0, 314, 113, 1)

	AtEQOn      = image.Pt(14, 18)
	AtEQAuto    = image.Pt(40, 18)
	AtEQPresets = image.Pt(217, 18)
	AtEQGraph   = image.Pt(86, 17)
	// EQCovered is the parts of eqmain.bmp that its title, buttons, graph and sliders draw over.
	EQCovered = func() []image.Rectangle {
		out := []image.Rectangle{
			image.Rect(0, 0, 275, 14), image.Rect(14, 18, 40, 30), image.Rect(40, 18, 72, 30),
			image.Rect(217, 18, 261, 30), image.Rect(86, 17, 199, 36),
		}
		return append(out, EQSliders...)
	}()
	// EQSliders are the preamp and the ten bands.
	EQSliders = func() []image.Rectangle {
		out := []image.Rectangle{image.Rect(21, 38, 21+14, 38+63)}
		for i := range 10 {
			out = append(out, image.Rect(78+i*18, 38, 78+i*18+14, 38+63))
		}
		return out
	}()
)

// EQBar is one of the 28 backgrounds of an equalizer slider, from the bottom to the top.
func EQBar(n int) Sprite { return sprite("eqmain", 13+(n%14)*15, 164+(n/14)*65, 14, 63) }

// The playlist frame.
var (
	PLTopLeft     = sprite("pledit", 0, 0, 25, 20)
	PLTitle       = sprite("pledit", 26, 0, 100, 20)
	PLTop         = sprite("pledit", 127, 0, 25, 20)
	PLTopRight    = sprite("pledit", 153, 0, 25, 20)
	PLLeft        = sprite("pledit", 0, 42, 12, 29)
	PLRight       = sprite("pledit", 31, 42, 20, 29)
	PLBottomLeft  = sprite("pledit", 0, 72, 125, 38)
	PLBottomRight = sprite("pledit", 126, 72, 150, 38)
	PLBottom      = sprite("pledit", 179, 0, 25, 38)
	PLScrollThumb = sprite("pledit", 52, 53, 8, 18)
	// PLMenuButton is the first of the four menu buttons at the bottom left: add, remove, select and misc.
	PLMenuButton = sprite("pledit", 14, 80, 22, 18)
	// PLMenuButtons is where PLBottomLeft has the four menu buttons.
	PLMenuButtons = []image.Rectangle{
		image.Rect(14, 80, 36, 98), image.Rect(43, 80, 65, 98), image.Rect(72, 80, 94, 98), image.Rect(101, 80, 123, 98),
	}
)
