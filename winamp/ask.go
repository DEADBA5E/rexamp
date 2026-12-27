package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"rexwinamp/internal/deck"
	"rexwinamp/internal/ui"
)

// shown is what the player looks like.
type shown struct {
	// Skin is the name of the active skin, or "" for none, and File is where it is.
	Skin   string `json:"skin"`
	File   string `json:"file"`
	Pixels bool   `json:"pixels"`
	// Source is where the colors are from: theme, skin or default.
	Source string `json:"source"`
}

// askSaved answers a method from the settings in the user's folder.
func askSaved(method, args string, out io.Writer) error {
	settings, skins, err := folders()
	if err != nil {
		return err
	}
	looks := ui.NewLooks()
	looks.Folder = skins
	return ask(settings, looks, method, args, out)
}

// ask prints the answer of a method, from the settings file, which it leaves as it is:
// the helper is the one that writes it.
func ask(settings string, looks *ui.Looks, method, args string, out io.Writer) error {
	d, err := deck.Peek(settings)
	if err != nil {
		return err
	}
	now := func() (shown, map[string]string) {
		colors, source := looks.Resolved(d)
		s := shown{File: d.Skin, Pixels: d.Pixels, Source: source}
		if d.Skin != "" {
			s.Skin = looks.Name(d)
		}
		return s, colors
	}
	var answer any
	switch method {
	case "skins":
		s, _ := now()
		answer = struct {
			Skins []ui.Installed `json:"skins"`
			shown
		}{looks.Installed(d), s}
	case "skin":
		var a struct {
			Name   *string `json:"name"`
			Pixels *bool   `json:"pixels"`
		}
		if args != "[]" && args != "" {
			if err := json.Unmarshal([]byte(args), &a); err != nil {
				return fmt.Errorf("reading the arguments: %w", err)
			}
		}
		if a.Name != nil {
			file := ""
			if *a.Name != "" {
				if file, err = looks.Find(d, *a.Name); err != nil {
					return err
				}
			}
			d.SetSkin(file, d.Pixels)
		}
		if a.Pixels != nil {
			d.SetSkin(d.Skin, *a.Pixels)
		}
		s, _ := now()
		if d.Message != "" {
			return errors.New(d.Message)
		}
		answer = s
	case "theme":
		theme, err := ui.ParseTheme([]byte(args))
		if err != nil {
			return err
		}
		d.SetTheme(theme)
		s, colors := now()
		save := "{}"
		if theme != nil {
			data, err := json.Marshal(theme)
			if err != nil {
				return fmt.Errorf("saving the theme: %w", err)
			}
			save = string(data)
		}
		answer = struct {
			shown
			Palette map[string]string `json:"palette"`
			Save    string            `json:"save"`
		}{s, colors, save}
	default:
		return errors.New("unknown method: " + method)
	}
	if err := json.NewEncoder(out).Encode(answer); err != nil {
		return fmt.Errorf("answering: %w", err)
	}
	return nil
}
