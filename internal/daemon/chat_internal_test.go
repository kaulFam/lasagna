package daemon

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/chat"
	"github.com/vaibhavkaul/lasagna/internal/store"
)

// A transcript read in pieces, with a line cut off at each read's end,
// reads as the whole of it does.
func TestReadChatInPieces(t *testing.T) {
	data, err := os.ReadFile("../chat/testdata/session.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "l.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := &Server{Store: db}
	w, err := db.Insert(api.Work{ID: "w-1", Summary: "x", Folder: dir, Session: "w-1"})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "t.jsonl")
	if _, err := db.SetTranscript(w.ID, path); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var all []api.ChatItem
	for off := 0; off < len(data); {
		// Pieces that end mid-line, of every size up to a few lines.
		n := min(len(data)-off, 337+off%911)
		if _, err := f.Write(data[off : off+n]); err != nil {
			t.Fatal(err)
		}
		off += n
		if _, all, _, err = s.readChat(w); err != nil {
			t.Fatal(err)
		}
	}
	want := chat.Parse(bytes.NewReader(data))
	if len(all) != len(want) {
		t.Fatalf("read in pieces: %d items, at once: %d", len(all), len(want))
	}
	for i := range want {
		if all[i].ID != want[i].ID || all[i].Kind != want[i].Kind || len(all[i].Calls) != len(want[i].Calls) {
			t.Fatalf("item %d: %+v, want %+v", i, all[i], want[i])
		}
	}
}
