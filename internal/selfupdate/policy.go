package selfupdate

import "time"

// Snooze is how long Remind Me Later keeps a version from asking again.
const Snooze = 24 * time.Hour

// Answers are what the person said to the versions offered so far.
type Answers struct {
	// Skipped is a version not to offer again; a newer one is offered.
	Skipped string
	// SnoozedUntil is when Remind Me Later runs out (Unix seconds).
	SnoozedUntil int64
	// Prompted is the version the update window last opened for by
	// itself: it opens once per version.
	Prompted string
}

// Prompt reports whether the update window should open by itself for
// latest, the newest version found ("" when nothing is newer).
func (a Answers) Prompt(latest string, now time.Time) bool {
	return a.Notice(latest) && latest != a.Prompted && now.Unix() >= a.SnoozedUntil
}

// Notice reports whether the one-line "vX is out" notices show latest.
func (a Answers) Notice(latest string) bool { return latest != "" && latest != a.Skipped }

// Skip is Skip This Version.
func (a Answers) Skip(v string) Answers {
	a.Skipped, a.Prompted = v, v
	return a
}

// Later is Remind Me Later: nothing opens for a day, then it asks again.
func (a Answers) Later(now time.Time) Answers {
	a.SnoozedUntil, a.Prompted = now.Add(Snooze).Unix(), ""
	return a
}

// Shown records that the window opened for v by itself.
func (a Answers) Shown(v string) Answers {
	a.Prompted = v
	return a
}
