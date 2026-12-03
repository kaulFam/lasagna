package main

import (
	"errors"
	"fmt"
	"runtime"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/browser"
)

const webUsage = `usage: lasagna web [on | off | open]
  lasagna web        whether the web UI is on, and its links
  lasagna web on     serve it to your other devices too, on every interface
  lasagna web off    stop serving it to them
  lasagna web open   open it in Chrome (the default browser without Chrome)
`

// runWeb shows, turns on or off, or opens the web UI. Its links hold the
// daemon's token, so opening one signs the browser in.
func runWeb(args []string) error {
	c, err := ensureDaemon()
	if err != nil {
		return err
	}
	sub := ""
	if len(args) > 0 {
		sub = args[0]
	}
	var st api.WebStatus
	switch sub {
	case "", "status":
		st, err = c.WebStatus()
	case "on":
		st, err = c.SetWeb(true)
		if err != nil {
			fmt.Printf("%s\nThe web UI still works on this %s: %s\n", err, machine(), st.URLLocal)
			return errors.New("the web UI is not served to other devices")
		}
	case "off":
		st, err = c.SetWeb(false)
	case "open":
		if st, err = c.WebStatus(); err != nil {
			return err
		}
		fmt.Println("Opening", st.URL())
		return browser.Open(st.URL())
	case "-h", "--help", "help":
		fmt.Print(webUsage)
		return nil
	default:
		fmt.Print(webUsage)
		return fmt.Errorf("unknown web command %q", sub)
	}
	if err != nil {
		return err
	}
	printWeb(st)
	return nil
}

func machine() string {
	if runtime.GOOS == "darwin" {
		return "Mac"
	}
	return "machine"
}

func printWeb(st api.WebStatus) {
	switch {
	case st.Listening != "" && st.URLNetwork != "":
		fmt.Printf("web: on, at %s\n", st.Listening)
		fmt.Printf("Open from your other devices: %s\n", st.URLNetwork)
		fmt.Println("Make sure they can reach this machine.")
	case st.Listening != "":
		fmt.Printf("web: on, at %s, but %s\n", st.Listening, st.Error)
	case st.Enabled:
		fmt.Printf("web: on, but not served yet: %s\n", st.Error)
	default:
		fmt.Println("web: off for other devices (`lasagna web on` serves it to them)")
	}
	fmt.Printf("  %-19s %s\n", "on this "+machine()+":", st.URLLocal)
	fmt.Println("The links hold the daemon's token: keep them to your own devices.")
}
