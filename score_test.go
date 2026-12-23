package audiobook_test

import (
	"math"
	"testing"

	sdk "github.com/beamfall/plugin-sdk"
	"github.com/beamfall/plugin-sdk/sdktest"

	audiobook "github.com/beamfall/plugin-audiobook"
)

func TestScoreConformance(t *testing.T) {
	sdktest.RunScoreConformance(t, audiobook.NewScorer(), []sdktest.ScoreVector{
		{
			Name:      "exact title and exact year",
			CandTitle: "The Way of Kings",
			CandYear:  2010,
			Parsed:    sdk.ParsedMedia{Title: "The Way of Kings", Year: 2010},
			Want:      1.0,
		},
		{
			Name:      "exact title without year",
			CandTitle: "Project Hail Mary",
			Parsed:    sdk.ParsedMedia{Title: "Project Hail Mary"},
			Want:      1.0,
		},
		{
			Name:      "containment title without year docks penalty",
			CandTitle: "Dune: Deluxe Edition",
			Parsed:    sdk.ParsedMedia{Title: "Dune"},
			Want:      0.60,
		},
		{
			Name:      "exact title with adjacent year",
			CandTitle: "Mistborn",
			CandYear:  2006,
			Parsed:    sdk.ParsedMedia{Title: "Mistborn", Year: 2007},
			Want:      (0.44*1.0 + 0.16*0.5) / 0.60,
		},
		{
			Name:      "exact title with later audiobook reissue year",
			CandTitle: "Dune",
			CandYear:  1965,
			Parsed:    sdk.ParsedMedia{Title: "Dune", Year: 2007},
			Want:      (0.44*1.0 + 0.16*0.25) / 0.60,
		},
		{
			Name:      "exact title with earlier parsed year conflicts",
			CandTitle: "Dune",
			CandYear:  2020,
			Parsed:    sdk.ParsedMedia{Title: "Dune", Year: 1965},
			Want:      0.44 / 0.60,
		},
		{
			Name:      "blank parsed title scores zero",
			CandTitle: "The Hobbit",
			CandYear:  1937,
			Parsed:    sdk.ParsedMedia{Title: "", Year: 1937},
			Want:      0.0,
		},
		{
			Name:      "blank candidate title scores zero",
			CandTitle: "",
			CandYear:  1937,
			Parsed:    sdk.ParsedMedia{Title: "The Hobbit", Year: 1937},
			Want:      0.0,
		},
		{
			Name:      "letterless title scaled below auto-apply",
			CandTitle: "1984",
			CandYear:  1949,
			Parsed:    sdk.ParsedMedia{Title: "1984", Year: 1949},
			Want:      0.70,
		},
		{
			Name:                "sequence agreement boosts containment",
			CandTitle:           "The Well of Ascension (Unabridged)",
			CandYear:            2007,
			CandSequence:        2,
			CandSequencePresent: true,
			Parsed:              sdk.ParsedMedia{Title: "The Well of Ascension", Year: 2007, Sequence: "2"},
			Want:                (0.44*0.85+0.16*1.0)/0.60 + 0.03,
		},
		{
			Name:                "sequence mismatch penalizes",
			CandTitle:           "Mistborn",
			CandYear:            2006,
			CandSequence:        3,
			CandSequencePresent: true,
			Parsed:              sdk.ParsedMedia{Title: "Mistborn", Year: 2006, Sequence: "1"},
			Want:                0.95,
		},
		{
			Name:           "popularity tiebreak nudges score within bounds",
			CandTitle:      "Foundation",
			CandYear:       1951,
			CandPopularity: 50,
			Parsed:         sdk.ParsedMedia{Title: "Foundation", Year: 1951},
			Want:           1.0,
		},
	})
}

func TestScorerAudiobookSignals(t *testing.T) {
	scorer := audiobook.NewScorer()

	t.Run("exact ISBN match in candidate ID", func(t *testing.T) {
		cand := sdk.Candidate{ID: "isbn:9780441172719", Title: "Dune"}
		parsed := sdk.ParsedMedia{
			Title: "Dune",
			Hints: map[string]string{"isbn": "978-0-441-17271-9"},
		}
		if got := scorer.Score(cand, parsed); got != 1.0 {
			t.Fatalf("Score = %v, want 1.0", got)
		}
	})

	t.Run("exact ASIN match in candidate ID", func(t *testing.T) {
		cand := sdk.Candidate{ID: "B002V1OF70", Title: "Dune (Unabridged)"}
		parsed := sdk.ParsedMedia{
			Title: "Dune",
			Hints: map[string]string{"asin": "b002v1of70"},
		}
		if got := scorer.Score(cand, parsed); got != 1.0 {
			t.Fatalf("Score = %v, want 1.0", got)
		}
	})

	t.Run("exact ISBN match in summary with differing title", func(t *testing.T) {
		cand := sdk.Candidate{
			ID:      "ol-1",
			Title:   "Completely Different Edition Title",
			Summary: "Edition ISBN 9780441172719.",
		}
		parsed := sdk.ParsedMedia{
			Title: "Dune",
			Hints: map[string]string{"isbn": "978-0-441-17271-9"},
		}
		if got := scorer.Score(cand, parsed); got != 0.85 {
			t.Fatalf("Score = %v, want 0.85", got)
		}
	})

	t.Run("exact ASIN match with blank title", func(t *testing.T) {
		cand := sdk.Candidate{ID: "B002V1OF70", Title: ""}
		parsed := sdk.ParsedMedia{
			Title: "Dune",
			Hints: map[string]string{"asin": "B002V1OF70"},
		}
		if got := scorer.Score(cand, parsed); got != 0.90 {
			t.Fatalf("Score = %v, want 0.90", got)
		}
	})

	t.Run("author and narrator similarity rank matching candidate higher", func(t *testing.T) {
		parsed := sdk.ParsedMedia{
			Title: "The Way of Kings",
			Year:  2010,
			Hints: map[string]string{
				"author":   "Brandon Sanderson",
				"narrator": "Michael Kramer",
			},
		}
		right := sdk.Candidate{
			Title:   "The Way of Kings",
			Year:    2010,
			Summary: "By Brandon Sanderson. Narrated by Michael Kramer and Kate Reading.",
		}
		wrongNarrator := sdk.Candidate{
			Title:   "The Way of Kings",
			Year:    2010,
			Summary: "By Brandon Sanderson. Narrated by Someone Else.",
		}
		wrongAuthor := sdk.Candidate{
			Title:   "The Way of Kings",
			Year:    2010,
			Summary: "By Another Writer. Narrated by Michael Kramer.",
		}

		sRight := scorer.Score(right, parsed)
		sWrongNarrator := scorer.Score(wrongNarrator, parsed)
		sWrongAuthor := scorer.Score(wrongAuthor, parsed)

		if sRight != 1.0 {
			t.Fatalf("right candidate score = %v, want 1.0", sRight)
		}
		if !(sRight > sWrongNarrator && sWrongNarrator > sWrongAuthor) {
			t.Fatalf("expected right (%v) > wrongNarrator (%v) > wrongAuthor (%v)",
				sRight, sWrongNarrator, sWrongAuthor)
		}
		if sWrongAuthor >= audiobook.AutoApplyThreshold {
			t.Fatalf("wrongAuthor score = %v, should stay below AutoApplyThreshold (%v)",
				sWrongAuthor, audiobook.AutoApplyThreshold)
		}
	})

	t.Run("diacritics and non-finite popularity stay bounded", func(t *testing.T) {
		cand := sdk.Candidate{
			Title:      "Les Misérables",
			Year:       1862,
			Popularity: math.NaN(),
		}
		parsed := sdk.ParsedMedia{
			Title:    "Les Miserables",
			Year:     1862,
			Sequence: "4.5",
		}
		got := scorer.Score(cand, parsed)
		if math.IsNaN(got) || got != 1.0 {
			t.Fatalf("Score = %v, want 1.0", got)
		}
	})

	t.Run("empty summary skips author weight instead of penalizing", func(t *testing.T) {
		cand := sdk.Candidate{
			Title:   "Dune",
			Summary: "",
		}
		parsed := sdk.ParsedMedia{
			Title: "Dune",
			Hints: map[string]string{"author": "Frank Herbert"},
		}
		got := scorer.Score(cand, parsed)
		if got != 1.0 {
			t.Fatalf("Score = %v, want 1.0 when summary is empty", got)
		}
		if got < audiobook.AutoApplyThreshold {
			t.Fatalf("Score = %v, want >= AutoApplyThreshold (%v)", got, audiobook.AutoApplyThreshold)
		}
	})
}
