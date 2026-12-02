package importer

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// dubWorld is an English Title whose download holds one Matroska file with
// these audio tracks, grabbed as a Release with no language in its name.
func dubWorld(t *testing.T, audio ...string) (world, int64) {
	t.Helper()
	const name = "Dune.Part.Two.2024.1080p.WEB.H264-GP-M-NLsubs"
	w, relID, _ := upgradeWorld(t, name, name, "")
	data, err := os.ReadFile(mkvFile(t, name+".mkv", audio...))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.dl, name+".mkv"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	err = w.s.Write(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE titles SET original_language = 'en'"); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE downloads SET files_seen = json_array(json_object('name', ?, 'size', ?)) WHERE id = ?`, name+".mkv", len(data), w.dlID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return w, relID
}

// A copy with only a dub is turned down, so the next search does not send
// the same Release again (it did: an untagged Dutch WEB-DL won three
// searches in a row on size and failed import each time).
func TestImportTurnsDownDubOnlyCopy(t *testing.T) {
	w, relID := dubWorld(t, "dut")
	var again []int64
	im := &Importer{Store: w.s, OnRejected: func(_ context.Context, id int64) { again = append(again, id) }}
	ctx := context.Background()
	imp, err := im.Import(ctx, w.dlID, false, domain.System)
	if err != nil {
		t.Fatal(err)
	}
	if imp.State != "rejected" {
		t.Fatalf("import %s %+v", imp.State, imp.Plan)
	}
	var rel domain.Release
	_ = database.Get(ctx, w.s.Read(), "releases", relID, &rel)
	if rel.State != "turned_down" || rel.Verdict["turned_down_reason"] != "the first audio track is NL, not the title's EN" {
		t.Fatalf("release %s %v", rel.State, rel.Verdict)
	}
	if sl := slotOf(t, w); sl.State != mediafiles.SlotRejected || sl.FileID != nil {
		t.Fatalf("slot %s", sl.State)
	}
	if entries, _ := os.ReadDir(w.lib); len(entries) != 0 {
		t.Fatal("a dub-only copy was placed")
	}
	if len(again) != 1 || again[0] != w.slotID {
		t.Fatalf("OnRejected %v", again)
	}
}

// A dub first with the Title's language after it may still be the right
// copy: it waits in Review and its Release stays as it was.
func TestImportHoldsDubFirstWithOriginal(t *testing.T) {
	w, relID := dubWorld(t, "dut", "eng")
	im := &Importer{Store: w.s, OnRejected: func(context.Context, int64) { t.Fatal("rejected a copy that has English audio") }}
	ctx := context.Background()
	if _, err := im.Import(ctx, w.dlID, false, domain.System); err != nil {
		t.Fatal(err)
	}
	var rel domain.Release
	_ = database.Get(ctx, w.s.Read(), "releases", relID, &rel)
	if rel.State == "turned_down" {
		t.Fatalf("release turned down: %v", rel.Verdict)
	}
	if sl := slotOf(t, w); sl.State != mediafiles.SlotNeedsADecision || sl.LastReason == nil || *sl.LastReason != "the first audio track is NL, not the title's EN" {
		t.Fatalf("slot %s %v", sl.State, sl.LastReason)
	}
}
