package ui

import "rexwinamp/internal/skin"

// Looks is the skin that every block shows, or none for the built-in look.
type Looks struct {
	skin   *skin.Skin
	colors *palette
}

func NewLooks() *Looks { return &Looks{colors: builtin} }

// Use shows a skin, or the built-in look for nil.
func (l *Looks) Use(s *skin.Skin) {
	l.skin, l.colors = s, builtin
	if s != nil {
		l.colors = themed(s)
	}
}

// Skin is the skin shown, or nil.
func (l *Looks) Skin() *skin.Skin { return l.skin }
