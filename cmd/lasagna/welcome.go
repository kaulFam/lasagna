package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

const welcomeText = `
  No work yet.

  Press n in the rail to start a piece of work.

  Describe what you want to do. Put a ticket key in it
  (B2B-123 ...) to link that ticket, or name a Jira space
  to create one.

  Ctrl+V in that box pastes a screenshot.
`

// runWelcome is the pane beside the rail in the home session. It prints the
// welcome and waits, since the pane closing would close the session.
func runWelcome() {
	fmt.Print("\033[2J\033[H" + welcomeText)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	<-stop
}
