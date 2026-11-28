package sources

import (
	"context"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// fallbackAsk is what the fallback Sources added to a search.
type fallbackAsk struct {
	found    []found
	failures []string
	answered int
	skipped  []skippedSource
}

// hasFallback says whether any Source is marked fallback, so a search with
// none judges its Releases once, as before fallback Sources existed.
func (s *Searcher) hasFallback(ctx context.Context) bool {
	srcs, err := database.Select[domain.Source](ctx, s.Store.Read(), "sources", anyState)
	if err != nil {
		return false
	}
	for _, src := range srcs {
		if src.UseFor.Fallback && src.State != "disabled" {
			return true
		}
	}
	return false
}

// anyPassed says whether a judged Release passed the Pick rules (chosen or
// held alike), which is when the fallback Sources are not asked.
func anyPassed(vs []mediafiles.Verdict) bool {
	for _, v := range vs {
		if v.Passed {
			return true
		}
	}
	return false
}

// askFallback asks the Sources marked fallback with the same query. It is
// called only when the other Sources gave no Release that passes or none of
// them answered, so a Source with a small daily allowance is spent where the
// others had nothing. A note it gives (tags keeping Sources apart) is left
// out: the search already said why for the other Sources.
func (s *Searcher) askFallback(ctx context.Context, r *jobs.Run, q Query, hand, tv bool, ti mediafiles.Title, versionID int64, ruleTags []string) (fallbackAsk, error) {
	fq := q
	fq.fallback = true
	got, failures, answered, skipped, _, err := s.askAll(ctx, r, fq, hand, tv, ti, versionID, ruleTags)
	if err != nil {
		return fallbackAsk{}, err
	}
	return fallbackAsk{found: got, failures: failures, answered: answered, skipped: skipped}, nil
}
