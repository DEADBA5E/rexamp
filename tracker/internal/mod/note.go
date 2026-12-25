package mod

import "fmt"

// ! Octaves 1 to 3 are the ones ProTracker plays. 0 and 4 come from later trackers.
var periods = [...]uint16{
	1712, 1616, 1524, 1440, 1356, 1280, 1208, 1140, 1076, 1016, 960, 907,
	856, 808, 762, 720, 678, 640, 604, 570, 538, 508, 480, 453,
	428, 404, 381, 360, 339, 320, 302, 285, 269, 254, 240, 226,
	214, 202, 190, 180, 170, 160, 151, 143, 135, 127, 120, 113,
	107, 101, 95, 90, 85, 80, 75, 71, 67, 63, 60, 56,
}

var names = [12]string{"C-", "C#", "D-", "D#", "E-", "F-", "F#", "G-", "G#", "A-", "A#", "B-"}

// Period returns the period of a semitone counted from C-0, or 0 outside the table.
func Period(semitone int) uint16 {
	if semitone < 0 || semitone >= len(periods) {
		return 0
	}
	return periods[semitone]
}

// Note returns the semitone nearest to a period.
func Note(period uint16) int {
	best, gap := 0, 1<<16
	for i, p := range periods {
		if d := max(int(p)-int(period), int(period)-int(p)); d < gap {
			best, gap = i, d
		}
	}
	return best
}

func NoteName(period uint16) string {
	if period == 0 {
		return "---"
	}
	return SemitoneName(Note(period))
}

func SemitoneName(n int) string { return fmt.Sprintf("%s%d", names[n%12], n/12) }
