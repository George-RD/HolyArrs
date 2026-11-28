package sources

import (
	"context"
	"database/sql"
	"net/http"
	"net/url"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// addFallbackSource adds a tv Source marked fallback behind the fixture's Source.
func addFallbackSource(t *testing.T, s *database.Store, u string) {
	t.Helper()
	src := &domain.Source{Name: "Backup", Protocol: "torrent", Format: "torznab", URL: u, AllowLocal: true,
		UseFor: domain.SourceUse{AutoSearch: true, HandSearch: true, Fallback: true}, Kinds: []string{"tv"},
		Categories: map[string][]int{"tv": {5000}}, Priority: 50, State: "enabled", Extra: map[string]string{}}
	if err := s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := database.Insert(tx, "sources", src, domain.System)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

const fallbackEpisode = "Copper.Valley.S01E02.1080p.WEB-DL.H.264-SPARE"

// A release from the other Sources that passes keeps the fallback Source unasked.
func TestFallback_NotAskedWhenOthersPass(t *testing.T) {
	main := &tvServer{answer: func(url.Values) []string { return []string{"Copper.Valley.S01E02.1080p.WEB-DL.H.264-QUILL"} }}
	backup := &tvServer{answer: func(url.Values) []string { return []string{fallbackEpisode} }}
	f := seedShow(t, main.start(t), nil)
	addFallbackSource(t, f.s, backup.start(t))
	j := runKind(t, f.fixture, &Searcher{Store: f.s}, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slots["S01E02"]}, nil)
	if j.State != "done" {
		t.Fatalf("job %s %+v", j.State, j.Error)
	}
	if len(backup.queries) != 0 {
		t.Fatalf("fallback Source asked %d times though the other Source had a passing release", len(backup.queries))
	}
	if r := relByName(t, f.fixture, "Copper.Valley.S01E02.1080p.WEB-DL.H.264-QUILL"); r.State != "chosen" {
		t.Fatalf("main release %s %v", r.State, reasonCodes(r))
	}
}

// Releases that all fail the Pick rules count as nothing, so the fallback
// Source is asked and its release is chosen.
func TestFallback_AskedWhenNothingPasses(t *testing.T) {
	main := &tvServer{answer: func(url.Values) []string { return []string{"Copper.Valley.S01E02.1080p.WEB-DL.H.264-QUILL|5"} }}
	backup := &tvServer{answer: func(url.Values) []string { return []string{fallbackEpisode} }}
	f := seedShow(t, main.start(t), nil)
	addFallbackSource(t, f.s, backup.start(t))
	j := runKind(t, f.fixture, &Searcher{Store: f.s}, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slots["S01E02"]}, nil)
	if j.State != "done" {
		t.Fatalf("job %s %+v", j.State, j.Error)
	}
	if len(backup.queries) != 1 {
		t.Fatalf("fallback Source asked %d times, want 1", len(backup.queries))
	}
	if r := relByName(t, f.fixture, fallbackEpisode); r.State != "chosen" {
		t.Fatalf("fallback release %s %v", r.State, reasonCodes(r))
	}
	if st := f.state(t, "S01E02"); st != mediafiles.SlotChosen {
		t.Fatalf("S01E02 is %s", st)
	}
}

// When the other Sources fail, the fallback Source still answers the search.
func TestFallback_AskedWhenOthersFail(t *testing.T) {
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("t") == "caps" {
			_, _ = w.Write([]byte(tvCaps))
			return
		}
		http.Error(w, "down", http.StatusInternalServerError)
	})
	backup := &tvServer{answer: func(url.Values) []string { return []string{fallbackEpisode} }}
	f := seedShow(t, srv.URL+"/api", nil)
	addFallbackSource(t, f.s, backup.start(t))
	j := runKind(t, f.fixture, &Searcher{Store: f.s}, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slots["S01E02"]}, nil)
	if len(backup.queries) != 1 {
		t.Fatalf("fallback Source asked %d times, want 1 (job %s %+v)", len(backup.queries), j.State, j.Error)
	}
	if r := relByName(t, f.fixture, fallbackEpisode); r.State != "chosen" {
		t.Fatalf("fallback release %s %v", r.State, reasonCodes(r))
	}
}

// A season search with nothing from the other Sources takes the fallback
// Source's pack, and a season with a passing pack leaves it unasked.
func TestFallback_SeasonSearch(t *testing.T) {
	main := &tvServer{answer: func(url.Values) []string { return nil }}
	backup := &tvServer{answer: func(url.Values) []string { return []string{"Copper.Valley.S01.1080p.WEB-DL.H.264-SPARE"} }}
	f := seedShow(t, main.start(t), nil)
	addFallbackSource(t, f.s, backup.start(t))
	j := runKind(t, f.fixture, &Searcher{Store: f.s}, jobs.KindSearchSeason, &domain.Subject{Type: "part", ID: f.parts[1]}, map[string]any{"version_id": f.verID})
	if j.State != "done" {
		t.Fatalf("job %s %+v", j.State, j.Error)
	}
	if len(backup.queries) != 1 || backup.queries[0].Get("season") != "1" || backup.queries[0].Has("ep") {
		t.Fatalf("fallback queries %v", backup.queries)
	}
	if r := relByName(t, f.fixture, "Copper.Valley.S01.1080p.WEB-DL.H.264-SPARE"); r.State != "chosen" {
		t.Fatalf("fallback pack %s %v", r.State, reasonCodes(r))
	}

	main2 := &tvServer{answer: func(url.Values) []string { return []string{"Copper.Valley.S01.1080p.WEB-DL.H.264-QUILL"} }}
	backup2 := &tvServer{answer: func(url.Values) []string { return []string{"Copper.Valley.S01.1080p.WEB-DL.H.264-SPARE"} }}
	f2 := seedShow(t, main2.start(t), nil)
	addFallbackSource(t, f2.s, backup2.start(t))
	runKind(t, f2.fixture, &Searcher{Store: f2.s}, jobs.KindSearchSeason, &domain.Subject{Type: "part", ID: f2.parts[1]}, map[string]any{"version_id": f2.verID})
	if len(backup2.queries) != 0 {
		t.Fatalf("fallback Source asked %d times beside a passing pack", len(backup2.queries))
	}
}
