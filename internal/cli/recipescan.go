package cli

import (
	"context"
	"fmt"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/planner"
	"github.com/Ludocius/creep/internal/reader"
	"github.com/Ludocius/creep/internal/recipe"
)

// checkRecipes loads every installed recipe through recipe.Checker.Load at
// the calibrated tier, after creep.lock verified its bytes (ADR 0028): a
// recipe whose fixtures fail is refused and fails the scan (exit 2), a
// model failure exits as the model's, and none is skipped, so a scan never
// runs with fewer recipes than the lock lists.
func (s *session) checkRecipes(ctx context.Context, tier calibrate.Tier) error {
	if len(s.installed) == 0 {
		return nil
	}
	rtier, err := readerTier(tier)
	if err != nil {
		return err
	}
	fmt.Fprintf(s.log.info(), "recipes: checking the fixtures of %d installed recipe files from ~/%s/%s, redacted, with the model before the scan uses their hints\n", len(s.installed), recipeStore, recipe.LockFile)
	checker := recipe.Checker{Model: s.model, Redactor: s.red, Tier: rtier}
	for _, in := range s.installed {
		r, _, err := checker.Load(ctx, in.Data, checkRecipePoC)
		if err != nil {
			return fmt.Errorf("installed recipe %s from %s: %w", in.Pin.File, in.Pin.Source, err)
		}
		// Advisory only (#371): the recipe still loads as pinned.
		warnSplitClass(s.log.warn(), "installed recipe "+in.Pin.File+" from "+in.Pin.Source, r)
		s.recipes = append(s.recipes, r)
	}
	return nil
}

// hintedBudget adds the hint note to each step's cost when recipes may add
// a HINT block, once per --stability sample, so the planner never plans
// more hinted calls than the budget pays for. Like planBudget it counts the
// note's bytes as the gateway does (gateway.SendTokens: the ratio, #520,
// or a token per byte for a model CLI charged the bound, #488). A zero
// step stays zero
// (planner.Build refuses it).
func hintedBudget(b planner.Budget, hinted bool, samples int, pricing gateway.Pricing) planner.Budget {
	if !hinted {
		return b
	}
	return withNote(b, reader.HintNoteTokens, samples, pricing)
}

// noRequestBudget adds the reader's no-request note (ADR 0051) to each
// step's cost when a sink of the scan may carry it. Every step pays for
// it, as for the hint: the planner sees one step cost, never which files
// handle requests.
func noRequestBudget(b planner.Budget, rs repoScan, tier reader.Tier, samples int, pricing gateway.Pricing) planner.Budget {
	for _, s := range rs.res.Sinks {
		if rs.res.NoRequest(s.File) {
			return withNote(b, reader.NoRequestNoteTokens(tier), samples, pricing)
		}
	}
	return b
}

// withNote adds n bytes of a system-prompt note to b's step cost, once per
// sample. A zero step stays zero (planner.Build refuses it).
func withNote(b planner.Budget, n, samples int, pricing gateway.Pricing) planner.Budget {
	if b.StepTokens == 0 {
		return b
	}
	b.StepTokens += uint32(gateway.SendTokens(pricing, n) * min(max(samples, 1), maxStability)) //nolint:gosec // G115: a few hundred times at most maxStability
	return b
}
