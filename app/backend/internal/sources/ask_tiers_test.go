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

// addTierSource adds a tv Source on a later search tier behind the
// fixture's Source, which is on tier 0.
func addTierSource(t *testing.T, s *database.Store, name, u string, tier int) {
	t.Helper()
	src := &domain.Source{Name: name, Protocol: "torrent", Format: "torznab", URL: u, AllowLocal: true,
		UseFor: domain.SourceUse{AutoSearch: true, HandSearch: true, Tier: tier}, Kinds: []string{"tv"},
		Categories: map[string][]int{"tv": {5000}}, Priority: 50, State: "enabled", Extra: map[string]string{}}
	if err := s.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := database.Insert(tx, "sources", src, domain.System)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

const tierEpisode = "Copper.Valley.S01E02.1080p.WEB-DL.H.264-SPARE"

// A release from tier 0 that passes keeps the later tier unasked.
func TestTier_NotAskedWhenLowerPasses(t *testing.T) {
	main := &tvServer{answer: func(url.Values) []string { return []string{"Copper.Valley.S01E02.1080p.WEB-DL.H.264-QUILL"} }}
	backup := &tvServer{answer: func(url.Values) []string { return []string{tierEpisode} }}
	f := seedShow(t, main.start(t), nil)
	addTierSource(t, f.s, "Backup", backup.start(t), 1)
	j := runKind(t, f.fixture, &Searcher{Store: f.s}, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slots["S01E02"]}, nil)
	if j.State != "done" {
		t.Fatalf("job %s %+v", j.State, j.Error)
	}
	if len(backup.queries) != 0 {
		t.Fatalf("tier 1 asked %d times though tier 0 had a passing release", len(backup.queries))
	}
	if r := relByName(t, f.fixture, "Copper.Valley.S01E02.1080p.WEB-DL.H.264-QUILL"); r.State != "chosen" {
		t.Fatalf("main release %s %v", r.State, reasonCodes(r))
	}
}

// Releases that all fail the Pick rules count as nothing, so the next tier
// is asked and its release is chosen.
func TestTier_AskedWhenNothingPasses(t *testing.T) {
	main := &tvServer{answer: func(url.Values) []string { return []string{"Copper.Valley.S01E02.1080p.WEB-DL.H.264-QUILL|5"} }}
	backup := &tvServer{answer: func(url.Values) []string { return []string{tierEpisode} }}
	f := seedShow(t, main.start(t), nil)
	addTierSource(t, f.s, "Backup", backup.start(t), 1)
	j := runKind(t, f.fixture, &Searcher{Store: f.s}, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slots["S01E02"]}, nil)
	if j.State != "done" {
		t.Fatalf("job %s %+v", j.State, j.Error)
	}
	if len(backup.queries) != 1 {
		t.Fatalf("tier 1 asked %d times, want 1", len(backup.queries))
	}
	if r := relByName(t, f.fixture, tierEpisode); r.State != "chosen" {
		t.Fatalf("tier 1 release %s %v", r.State, reasonCodes(r))
	}
	if st := f.state(t, "S01E02"); st != mediafiles.SlotChosen {
		t.Fatalf("S01E02 is %s", st)
	}
}

// When tier 0 fails, the next tier still answers the search.
func TestTier_AskedWhenLowerFails(t *testing.T) {
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("t") == "caps" {
			_, _ = w.Write([]byte(tvCaps))
			return
		}
		http.Error(w, "down", http.StatusInternalServerError)
	})
	backup := &tvServer{answer: func(url.Values) []string { return []string{tierEpisode} }}
	f := seedShow(t, srv.URL+"/api", nil)
	addTierSource(t, f.s, "Backup", backup.start(t), 1)
	j := runKind(t, f.fixture, &Searcher{Store: f.s}, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slots["S01E02"]}, nil)
	if len(backup.queries) != 1 {
		t.Fatalf("tier 1 asked %d times, want 1 (job %s %+v)", len(backup.queries), j.State, j.Error)
	}
	if r := relByName(t, f.fixture, tierEpisode); r.State != "chosen" {
		t.Fatalf("tier 1 release %s %v", r.State, reasonCodes(r))
	}
}

// Tiers are walked lowest first and the walk stops at the first tier with a
// release that passes: tier 1 finds nothing, tier 2 has one, tier 5 is
// never asked.
func TestTier_WalksUpAndStops(t *testing.T) {
	main := &tvServer{answer: func(url.Values) []string { return nil }}
	second := &tvServer{answer: func(url.Values) []string { return nil }}
	third := &tvServer{answer: func(url.Values) []string { return []string{tierEpisode} }}
	last := &tvServer{answer: func(url.Values) []string { return []string{"Copper.Valley.S01E02.1080p.WEB-DL.H.264-LAST"} }}
	f := seedShow(t, main.start(t), nil)
	addTierSource(t, f.s, "Last", last.start(t), 5)
	addTierSource(t, f.s, "Third", third.start(t), 2)
	addTierSource(t, f.s, "Second", second.start(t), 1)
	j := runKind(t, f.fixture, &Searcher{Store: f.s}, jobs.KindSearchSlot, &domain.Subject{Type: "slot", ID: f.slots["S01E02"]}, nil)
	if j.State != "done" {
		t.Fatalf("job %s %+v", j.State, j.Error)
	}
	// A Source that finds nothing by id is asked again by title, so an empty
	// tier answers as many queries as the empty tier 0 did.
	if len(second.queries) != len(main.queries) || len(third.queries) != 1 || len(last.queries) != 0 {
		t.Fatalf("asked tier 0 %d, tier 1 %d, tier 2 %d, tier 5 %d times; want tier 1 like tier 0, then 1, 0",
			len(main.queries), len(second.queries), len(third.queries), len(last.queries))
	}
	if r := relByName(t, f.fixture, tierEpisode); r.State != "chosen" {
		t.Fatalf("tier 2 release %s %v", r.State, reasonCodes(r))
	}
}

// A season search with nothing from tier 0 takes the next tier's pack, and
// a season with a passing pack leaves it unasked.
func TestTier_SeasonSearch(t *testing.T) {
	main := &tvServer{answer: func(url.Values) []string { return nil }}
	backup := &tvServer{answer: func(url.Values) []string { return []string{"Copper.Valley.S01.1080p.WEB-DL.H.264-SPARE"} }}
	f := seedShow(t, main.start(t), nil)
	addTierSource(t, f.s, "Backup", backup.start(t), 1)
	j := runKind(t, f.fixture, &Searcher{Store: f.s}, jobs.KindSearchSeason, &domain.Subject{Type: "part", ID: f.parts[1]}, map[string]any{"version_id": f.verID})
	if j.State != "done" {
		t.Fatalf("job %s %+v", j.State, j.Error)
	}
	if len(backup.queries) != 1 || backup.queries[0].Get("season") != "1" || backup.queries[0].Has("ep") {
		t.Fatalf("tier 1 queries %v", backup.queries)
	}
	if r := relByName(t, f.fixture, "Copper.Valley.S01.1080p.WEB-DL.H.264-SPARE"); r.State != "chosen" {
		t.Fatalf("tier 1 pack %s %v", r.State, reasonCodes(r))
	}

	main2 := &tvServer{answer: func(url.Values) []string { return []string{"Copper.Valley.S01.1080p.WEB-DL.H.264-QUILL"} }}
	backup2 := &tvServer{answer: func(url.Values) []string { return []string{"Copper.Valley.S01.1080p.WEB-DL.H.264-SPARE"} }}
	f2 := seedShow(t, main2.start(t), nil)
	addTierSource(t, f2.s, "Backup", backup2.start(t), 1)
	runKind(t, f2.fixture, &Searcher{Store: f2.s}, jobs.KindSearchSeason, &domain.Subject{Type: "part", ID: f2.parts[1]}, map[string]any{"version_id": f2.verID})
	if len(backup2.queries) != 0 {
		t.Fatalf("tier 1 asked %d times beside a passing pack", len(backup2.queries))
	}
}
