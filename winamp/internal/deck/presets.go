package deck

// Preset is a named set of equalizer sliders, in dB.
type Preset struct {
	Name  string
	Gains [10]float64
}

var Presets = []Preset{
	{"Flat", [10]float64{}},
	{"Classical", [10]float64{0, 0, 0, 0, 0, 0, -7, -7, -7, -10}},
	{"Club", [10]float64{0, 0, 8, 6, 6, 6, 3, 0, 0, 0}},
	{"Dance", [10]float64{10, 7, 2, 0, 0, -6, -7, -7, 0, 0}},
	{"Full Bass", [10]float64{10, 10, 10, 6, 2, -4, -8, -10, -11, -11}},
	{"Full Treble", [10]float64{-10, -10, -10, -4, 2, 11, 12, 12, 12, 12}},
	{"Laptop", [10]float64{5, 11, 6, -3, -2, 2, 5, 10, 12, 12}},
	{"Large Hall", [10]float64{10, 10, 6, 6, 0, -5, -5, -5, 0, 0}},
	{"Live", [10]float64{-5, 0, 4, 6, 6, 6, 4, 2, 2, 2}},
	{"Party", [10]float64{7, 7, 0, 0, 0, 0, 0, 0, 7, 7}},
	{"Pop", [10]float64{-2, 5, 7, 8, 6, 0, -2, -2, -2, -2}},
	{"Reggae", [10]float64{0, 0, 0, -6, 0, 6, 6, 0, 0, 0}},
	{"Rock", [10]float64{8, 5, -6, -8, -3, 4, 9, 11, 11, 11}},
	{"Ska", [10]float64{-2, -5, -4, 0, 4, 6, 9, 10, 11, 10}},
	{"Soft", [10]float64{5, 2, 0, -2, 0, 4, 8, 10, 11, 12}},
	{"Soft Rock", [10]float64{4, 4, 2, 0, -4, -6, -3, 0, 2, 9}},
	{"Techno", [10]float64{8, 6, 0, -6, -5, 0, 8, 10, 10, 9}},
}
