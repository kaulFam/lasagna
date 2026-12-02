package daemon

import (
	"time"

	"github.com/vaibhavkaul/lasagna/internal/cloud"
)

// UseProvider points every provider at f and makes a new machine's waits
// short, for tests; restore puts things back.
func UseProvider(f func(name, key string) cloud.Provider) (restore func()) {
	old, oldPoll := newProvider, pollEvery
	newProvider, pollEvery = f, 10*time.Millisecond
	return func() { newProvider, pollEvery = old, oldPoll }
}
