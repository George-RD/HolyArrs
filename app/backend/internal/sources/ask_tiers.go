package sources

import (
	"context"
	"slices"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// MaxTier is the highest search tier a Source can have.
const MaxTier = 9

// tierAsk is what the Sources of one later tier added to a search.
type tierAsk struct {
	found    []found
	failures []string
	answered int
	skipped  []skippedSource
}

// laterTiers lists the search tiers above 0 that a Source in use has, lowest
// first. With none, a search judges its Releases once, as before tiers
// existed.
func (s *Searcher) laterTiers(ctx context.Context) []int {
	srcs, err := database.Select[domain.Source](ctx, s.Store.Read(), "sources", anyState)
	if err != nil {
		return nil
	}
	var out []int
	for _, src := range srcs {
		if t := src.UseFor.Tier; t > 0 && src.State != "disabled" && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	slices.Sort(out)
	return out
}

// anyPassed says whether a judged Release passed the Pick rules (chosen or
// held alike), which is when the next tier is not asked.
func anyPassed(vs []mediafiles.Verdict) bool {
	for _, v := range vs {
		if v.Passed {
			return true
		}
	}
	return false
}

// askTier asks the Sources of one tier with the same query. It is called
// only when the lower tiers gave no Release that passes or none of them
// answered, so a Source with a small daily allowance is spent where the
// others had nothing. A note it gives (tags keeping Sources apart) is left
// out: the search already said why for the lower tiers.
func (s *Searcher) askTier(ctx context.Context, r *jobs.Run, q Query, tier int, hand, tv bool, ti mediafiles.Title, versionID int64, ruleTags []string) (tierAsk, error) {
	tq := q
	tq.tier = tier
	got, failures, answered, skipped, _, err := s.askAll(ctx, r, tq, hand, tv, ti, versionID, ruleTags)
	if err != nil {
		return tierAsk{}, err
	}
	return tierAsk{found: got, failures: failures, answered: answered, skipped: skipped}, nil
}
