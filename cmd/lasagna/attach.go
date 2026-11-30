package main

import (
	"errors"

	"github.com/vaibhavkaul/lasagna/internal/client"
	"github.com/vaibhavkaul/lasagna/internal/termview"
)

// runAttach is `lasagna attach <node>:<id>`: the agent pane of a session
// on this machine that shows another machine's work.
func runAttach(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: lasagna attach <node>:<work id>")
	}
	c, err := client.Local()
	if err != nil {
		return err
	}
	return termview.Run(c, args[0])
}
