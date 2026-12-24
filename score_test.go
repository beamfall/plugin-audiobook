package audiobook_test

import (
	"math"
	"strings"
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

func TestParsedScoringHints(t *testing.T) {
	p := audiobook.New()
	const path = "/lib/Dune [B000000000]/01.m4b"
	probe := sdk.ParseProbe{Tags: map[string]string{
		"album": "Dune", "album_artist": "Frank Herbert", "artist": "Other", "composer": "Simon Vance",
		"isbn": "978-0-441-17271-9", "----:com.apple.itunes:asin": "B002V1OF70",
	}}
	file, ok := p.Parse(path, probe)
	group, reason, handled := p.ParseDirectory("/lib/Dune [B000000000]", map[string]sdk.ParseProbe{
		path: probe, "/lib/Dune [B000000000]/02.m4b": {},
	}, false)
	if !ok || !handled || reason != "" {
		t.Fatalf("ok=%v handled=%v reason=%q", ok, handled, reason)
	}
	for _, parsed := range []sdk.ParsedMedia{file, group[path]} {
		if err := sdk.ValidateParseHints(parsed); err != nil {
			t.Fatal(err)
		}
		for key, want := range map[string]string{"author": "Frank Herbert", "narrator": "Simon Vance", "isbn": "978-0-441-17271-9", "asin": "B002V1OF70"} {
			if parsed.Hints[key] != want {
				t.Errorf("%s: got hints %v, want %q", key, parsed.Hints, want)
			}
		}
		for _, id := range []string{"isbn:9780441172719", "asin:B002V1OF70"} {
			if got := audiobook.NewScorer().Score(sdk.Candidate{Title: "Dune Deluxe", ID: id}, parsed); got != 1 {
				t.Errorf("%s score=%v", id, got)
			}
		}
	}
	probe.Tags["album_artist"] = strings.Repeat("é", 129)
	file, _ = p.Parse(path, probe)
	if sdk.ValidateParseHints(file) != nil || file.Hints["author"] != "" || file.Hints["asin"] != "B002V1OF70" {
		t.Fatalf("oversize hint handling: %v", file.Hints)
	}
	file, _ = p.Parse(path, sdk.ParseProbe{Tags: map[string]string{
		"author": "Frank Herbert", "narrator": "Simon Vance", "composer": "Other", "audible_asin": "B002V1OF70",
	}})
	if file.Hints["asin"] != "B002V1OF70" || file.Hints["narrator"] != "Simon Vance" {
		t.Fatalf("tag precedence: %v", file.Hints)
	}
	cand := sdk.Candidate{Title: file.Title, Summary: "Author: Another Writer\nNarrator: Simon Vance"}
	if got := audiobook.NewScorer().Score(cand, file); got >= audiobook.AutoApplyThreshold {
		t.Fatalf("conflicting author score = %v, want manual review", got)
	}
}

func TestCreditLists(t *testing.T) {
	scorer := audiobook.NewScorer()
	const authors = "Brian Christian; Tom Griffiths"
	const narrators = "Alice Smith; Ben Jones"
	for _, tc := range []struct{ role, names, summary string }{
		{"author", authors, "Author: " + authors},
		{"author", authors, "Authors: " + authors + "; foreword by Another Writer"},
		{"narrator", narrators, "Narrated by " + narrators},
		{"narrator", narrators, "Narrators: " + narrators + "; Producer: Another Reader"},
		{"author", authors, "Written by " + authors + "; Narrator: " + narrators},
		{"narrator", narrators, "By " + authors + ". Read by " + narrators},
	} {
		parsed := sdk.ParsedMedia{Title: "Algorithms to Live By", Hints: map[string]string{tc.role: tc.names}}
		cand := sdk.Candidate{Title: parsed.Title + " Deluxe", Summary: tc.summary}
		got := scorer.Score(cand, parsed)
		cand.Summary = strings.ReplaceAll(tc.summary, "; ", ", ")
		if want := scorer.Score(cand, parsed); got != want || got < audiobook.AutoApplyThreshold {
			t.Errorf("%q: score %v, want %v", tc.summary, got, want)
		}
	}
	parsed := sdk.ParsedMedia{Title: "Dune", Hints: map[string]string{"author": authors}}
	cand := sdk.Candidate{Title: "Dune", Summary: "Author: Other Writer; Narrator: " + authors}
	if got := scorer.Score(cand, parsed); got >= audiobook.AutoApplyThreshold {
		t.Errorf("narrator credited as author: %v", got)
	}
}

func TestPlotPunctuationIsNotAByline(t *testing.T) {
	scorer := audiobook.NewScorer()
	parsed := sdk.ParsedMedia{Title: "Dune", Hints: map[string]string{"author": "Frank Herbert"}}
	for _, summary := range []string{
		"By day, Paul is haunted by visions.",
		"By dawn the city burns. Narrated by Simon Vance.",
		"By then she knew. Narrated by Simon Vance.",
		"By day. Narrated by Simon Vance.",
		"By himself. Narrated by Simon Vance.",
		"By sunrise Paul flees. Narrated by Simon Vance.",
		"By night, one man hunts. Narrated by Simon Vance.",
		"By night; the camp is surrounded by enemies.",
		"By dawn, one thing is clear: Paul must leave.",
		"By noon. Arrakis: a world without rain.",
		"By sunrise, Paul faces a choice: fight or flee. Narrated by Simon Vance.",
		"By day, Paul is haunted by visions. Narrated by Simon Vance.",
	} {
		cand := sdk.Candidate{Title: parsed.Title, Summary: summary}
		if got := scorer.Score(cand, parsed); got != 1 {
			t.Errorf("%q: score %v, want 1", summary, got)
		}
	}
}

func TestLowercaseBylineKeepsAuthorConflict(t *testing.T) {
	scorer := audiobook.NewScorer()
	parsed := sdk.ParsedMedia{Title: "Dune", Hints: map[string]string{"author": "Frank Herbert"}}
	for _, byline := range []string{
		"By bell hooks.", "By adrienne maree brown.", "By e. e. cummings.", "By bell hooks,",
		"By bell hooks and amalia mesa-bains.", "By bell hooks; adrienne maree brown.",
		"By sapphire.", "By bell hooks and Cornel West.",
	} {
		cand := sdk.Candidate{Title: parsed.Title, Summary: byline + " Narrated by Jane Smith."}
		if got := scorer.Score(cand, parsed); got >= audiobook.AutoApplyThreshold {
			t.Errorf("%q: score %v, want below %v", byline, got, audiobook.AutoApplyThreshold)
		}
	}
}

func TestContributorBoundaries(t *testing.T) {
	scorer := audiobook.NewScorer()
	for _, tc := range []struct{ role, credit, suffix string }{
		{"author", "Author: Other Writer", "; foreword by Frank Herbert"},
		{"author", "By Other Writer; foreword by Another Writer", "; Read by Frank Herbert"},
		{"author", "Written by Other Writer", ". Introduction by Frank Herbert"},
		{"author", "Author: Other Writer", "; Translation: Frank Herbert"},
		{"author", "Author: Other Writer", ", with a preface by Frank Herbert"},
		{"narrator", "Narrated by Other Reader", "; afterword by Frank Herbert"},
		{"narrator", "Read by Other Reader", "; Sound design: Frank Herbert"},
		{"narrator", "Narrator: Other Reader", "; edited by Frank Herbert"},
		{"narrator", "Narrator: Other Reader", "; Author: Frank Herbert"},
	} {
		parsed := sdk.ParsedMedia{Title: "Dune", Hints: map[string]string{tc.role: "Frank Herbert"}}
		cand := sdk.Candidate{Title: "Dune", Summary: tc.credit}
		want := scorer.Score(cand, parsed)
		cand.Summary += tc.suffix
		if got := scorer.Score(cand, parsed); got != want || (tc.role == "author" && got >= audiobook.AutoApplyThreshold) {
			t.Errorf("%q: score %v, want unchanged conflict score %v", cand.Summary, got, want)
		}
	}
	for _, role := range []string{"author", "narrator"} {
		parsed := sdk.ParsedMedia{Title: "Dune", Hints: map[string]string{role: "Frank Herbert"}}
		cand := sdk.Candidate{Title: "Dune Deluxe"}
		want := scorer.Score(cand, parsed)
		cand.Summary = "Foreword by Frank Herbert"
		if got := scorer.Score(cand, parsed); got != want {
			t.Errorf("foreword corroborated missing %s: score %v, want %v", role, got, want)
		}
	}
}

func TestIdentifierOverrides(t *testing.T) {
	file, ok := audiobook.New().Parse("/lib/Dune/book.m4b", sdk.ParseProbe{Tags: map[string]string{
		"isbn": "unknown", "asin": "adventures", "artist": "Frank Herbert",
	}})
	if !ok || file.Hints["isbn"] != "" || file.Hints["asin"] != "" || file.Hints["author"] != "Frank Herbert" {
		t.Fatalf("malformed identifiers should be omitted independently: %+v", file)
	}
	for _, tc := range []struct {
		key, value string
		want       float64
	}{
		{"isbn", "unknown", 0}, {"asin", "adventures", 0}, {"asin", "B0INVALID!", 0},
		{"isbn", "0000000000", 0}, {"isbn", "9780441172718", 0}, {"isbn", "1234567890123", 0},
		{"isbn", "0-8044-2957-X", 0.85}, {"isbn", "9780441172719", 0.85}, {"asin", "b002v1of70", 0.85},
	} {
		parsed := sdk.ParsedMedia{Title: "Dune", Hints: map[string]string{tc.key: tc.value}}
		for _, cand := range []sdk.Candidate{
			{Title: "Other", Summary: "The " + tc.value + "."},
			{Title: "Other", ID: tc.key + ":" + tc.value},
		} {
			if got := audiobook.NewScorer().Score(cand, parsed); got != tc.want {
				t.Errorf("%s=%s candidate=%+v score=%v, want %v", tc.key, tc.value, cand, got, tc.want)
			}
		}
	}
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

	t.Run("plot summaries provide no conflicting credits", func(t *testing.T) {
		parsed := sdk.ParsedMedia{Title: "Dune", Year: 1965, Hints: map[string]string{
			"author": "Frank Herbert", "narrator": "Simon Vance",
		}}
		for _, summary := range []string{"A desert planet is torn by war.", "Simon travels to a remote world.", "By day the desert burns.", "By Christmas the city has fallen.", "By Frank Herbert. A desert planet is torn by war."} {
			cand := sdk.Candidate{Title: parsed.Title, Year: parsed.Year, Summary: summary}
			if got := scorer.Score(cand, parsed); got != 1 {
				t.Errorf("Score(%q) = %v, want 1", summary, got)
			}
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

func TestScorerReadsOneTitleThroughPunctuation(t *testing.T) {
	for _, tc := range []struct{ parsed, candidate, author, credit string }{
		{"Enders Game", "Ender's Game", "Orson Scott Card", "Orson Scott Card"},
		{"The Handmaids Tale", "The Handmaid\u2019s Tale", "Margaret Atwood", "Margaret Atwood"},
		{"Pride & Prejudice", "Pride and Prejudice", "Jane Austen", "Jane Austen"},
		{"Ender_s Game", "Ender's Game", "Orson Scott Card", "Orson Scott Card"},
		{"The Things They Carried", "The Things They Carried", "Tim O Brien", "Tim O'Brien"},
		{"Salems Lot", "'Salem's Lot", "Stephen King", "Stephen King"},
		{"The Things They Carried", "The Things They Carried", "Tim OBrien", "Tim O'Brien"},
		{"Relic", "Relic", "Douglas Preston & Lincoln Child", "Douglas Preston, Lincoln Child"},
	} {
		got := audiobook.NewScorer().Score(
			sdk.Candidate{Title: tc.candidate, Summary: "Written by " + tc.credit},
			sdk.ParsedMedia{Title: tc.parsed, Hints: map[string]string{"author": tc.author}},
		)
		if got != 1 {
			t.Errorf("%q by %q against %q by %q = %.3f, want 1", tc.parsed, tc.author, tc.candidate, tc.credit, got)
		}
	}
	other := audiobook.NewScorer().Score(
		sdk.Candidate{Title: "Ender's Shadow", Summary: "Written by Orson Scott Card"},
		sdk.ParsedMedia{Title: "Enders Game", Hints: map[string]string{"author": "Orson Scott Card"}},
	)
	if other >= audiobook.AutoApplyThreshold {
		t.Errorf("another book by the same author scored %.3f, want below %.2f", other, audiobook.AutoApplyThreshold)
	}
}
