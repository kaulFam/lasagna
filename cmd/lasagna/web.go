package main

import (
	"flag"
	"fmt"
	"net/url"
	"strings"

	"github.com/vaibhavkaul/lasagna/internal/config"
)

// runWeb prints a link that signs a browser in to the web UI. The code in it
// works once and for ten minutes.
func runWeb(args []string) error {
	fs := flag.NewFlagSet("web", flag.ExitOnError)
	base := fs.String("url", "", "the address the browser reaches the daemon on (default http://<daemon addr>)")
	_ = fs.Parse(args)
	c, err := ensureDaemon()
	if err != nil {
		return err
	}
	code, err := c.LoginCode()
	if err != nil {
		return err
	}
	b := *base
	if b == "" {
		b = "http://" + config.Addr()
		if addr, err := config.ReadAddr(config.Home()); err == nil {
			b = "http://" + addr
		}
	}
	fmt.Printf("%s/login?code=%s\n", strings.TrimRight(b, "/"), url.QueryEscape(code))
	fmt.Println("The link signs in once and expires in 10 minutes. Run `lasagna web` again for a new one.")
	return nil
}
