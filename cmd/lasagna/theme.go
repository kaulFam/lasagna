package main

import (
	"fmt"
	"strings"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/theme"
)

const themeUsage = `usage: lasagna theme [list | <name>]
  lasagna theme          the theme every Lasagna UI on this machine uses
  lasagna theme list     the built-in themes
  lasagna theme <name>   use one, by id or name ("win95" or "Windows 95")
`

const appearanceUsage = `usage: lasagna appearance [system | light | dark]
  lasagna appearance          whether the UIs follow the system, or are always light or dark
  lasagna appearance <mode>   change it
`

// runTheme shows, lists or changes the machine's theme.
func runTheme(args []string) error {
	name := strings.TrimSpace(strings.Join(args, " "))
	switch name {
	case "-h", "--help", "help":
		fmt.Print(themeUsage)
		return nil
	}
	c, err := ensureDaemon()
	if err != nil {
		return err
	}
	var a api.Appearance
	switch name {
	case "", "list", "ls":
		if a, err = c.Appearance(); err != nil {
			return err
		}
	default:
		if a, err = c.SetAppearance(api.SetAppearance{Theme: name}); err != nil {
			return err
		}
	}
	if name == "list" || name == "ls" {
		for _, t := range a.Themes {
			mark := "  "
			if t.ID == a.Theme {
				mark = "* "
			}
			fmt.Printf("%s%-14s %-14s %s\n", mark, t.ID, t.Name, t.About)
		}
		return nil
	}
	t, _ := theme.Get(a.Theme)
	fmt.Printf("theme: %s (%s), appearance: %s\n", t.Name, t.ID, a.Mode)
	return nil
}

// runAppearance shows or changes the machine's appearance mode.
func runAppearance(args []string) error {
	mode := ""
	if len(args) > 0 {
		mode = strings.ToLower(args[0])
	}
	switch mode {
	case "-h", "--help", "help":
		fmt.Print(appearanceUsage)
		return nil
	}
	if mode != "" && !theme.ValidMode(mode) {
		fmt.Print(appearanceUsage)
		return fmt.Errorf("unknown appearance %q", mode)
	}
	c, err := ensureDaemon()
	if err != nil {
		return err
	}
	var a api.Appearance
	if mode == "" {
		a, err = c.Appearance()
	} else {
		a, err = c.SetAppearance(api.SetAppearance{Mode: mode})
	}
	if err != nil {
		return err
	}
	fmt.Printf("appearance: %s, theme: %s\n", a.Mode, a.Theme)
	return nil
}
