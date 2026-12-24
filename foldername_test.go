package audiobook

import (
	"reflect"
	"testing"

	sdk "github.com/beamfall/plugin-sdk"
)

// TestParseFolderName pins the book-folder grammar (CORE-3483): every Tower
// library pattern from the ticket, then Audiobookshelf's folder grammar.
func TestParseFolderName(t *testing.T) {
	tests := []struct {
		name, raw, tagAuthor, parent string
		want                         folderName
	}{
		// Tower: author left in untagged titles.
		{name: "author - title", raw: "Amy Poehler - Yes Please",
			want: folderName{Title: "Yes Please", Authors: []string{"Amy Poehler"}}},
		{name: "author - three word title", raw: "Charles Duhigg - Smarter Faster Better",
			want: folderName{Title: "Smarter Faster Better", Authors: []string{"Charles Duhigg"}}},
		{name: "title - author with initial", raw: "Rich Dad Poor Dad... - Robert T. Kiyosaki",
			want: folderName{Title: "Rich Dad Poor Dad...", Authors: []string{"Robert T. Kiyosaki"}}},
		{name: "credentialed author", raw: "Jack Morin, PhD - The Erotic Mind",
			want: folderName{Title: "The Erotic Mind", Authors: []string{"Jack Morin"}}},
		{name: "tag author decides title - author", raw: "Yes Please - Amy Poehler", tagAuthor: "Amy Poehler",
			want: folderName{Title: "Yes Please", Authors: []string{"Amy Poehler"}}},
		{name: "tag author decides author - title", raw: "Smarter Faster Better - Charles Duhigg", tagAuthor: "Charles Duhigg",
			want: folderName{Title: "Smarter Faster Better", Authors: []string{"Charles Duhigg"}}},
		{name: "title by author", raw: "Yes Please by Amy Poehler",
			want: folderName{Title: "Yes Please", Authors: []string{"Amy Poehler"}}},
		{name: "by inside a title stays", raw: "Stand by Me",
			want: folderName{Title: "Stand by Me"}},
		// Tower: abridgement and format noise.
		{name: "unabridged", raw: "The Body Keeps the Score (Unabridged)",
			want: folderName{Title: "The Body Keeps the Score", Abridged: "unabridged"}},
		{name: "abridged dash", raw: "The Hobbit - Abridged",
			want: folderName{Title: "The Hobbit", Abridged: "abridged"}},
		{name: "m4b bracket", raw: "The Power of Habit (M4B)",
			want: folderName{Title: "The Power of Habit"}},
		{name: "bitrate bracket", raw: "The Power of Now [M4B - 64 Kbps]",
			want: folderName{Title: "The Power of Now"}},
		{name: "dash mp3", raw: "The Lean Startup - mp3",
			want: folderName{Title: "The Lean Startup"}},
		{name: "underscore mp3", raw: "The_Lean_Startup_mp3",
			want: folderName{Title: "The Lean Startup"}},
		{name: "v0 what.cd", raw: "The Road [V0] (What.cd)",
			want: folderName{Title: "The Road"}},
		// Tower: series in brackets.
		{name: "series comma book", raw: "Yours Truly [Part of Your World, Book 2]",
			want: folderName{Title: "Yours Truly", Series: "Part of Your World", Sequence: "2"}},
		{name: "series hash", raw: "It Starts with Us (It Ends with Us #2)",
			want: folderName{Title: "It Starts with Us", Series: "It Ends with Us", Sequence: "2"}},
		{name: "series number", raw: "Empire of Storms [Throne of Glass 5]",
			want: folderName{Title: "Empire of Storms", Series: "Throne of Glass", Sequence: "5"}},
		{name: "book n - title", raw: "Book 4 - Harry Potter and the Goblet of Fire",
			want: folderName{Title: "Harry Potter and the Goblet of Fire", Sequence: "4"}},
		{name: "part bracket stays in title", raw: "The Stand (Part 1)",
			want: folderName{Title: "The Stand (Part 1)"}},
		// Tower: identifiers and years.
		{name: "asin", raw: "Atomic Habits [B07RFSSYBH]",
			want: folderName{Title: "Atomic Habits", ASIN: "B07RFSSYBH"}},
		{name: "isbn10", raw: "Thinking in Systems [1603580557]",
			want: folderName{Title: "Thinking in Systems", ISBN: "1603580557"}},
		{name: "isbn13 hyphenated", raw: "Thinking in Systems [ISBN 978-1-60358-055-7]",
			want: folderName{Title: "Thinking in Systems", ISBN: "9781603580557"}},
		{name: "bracket year", raw: "The Goldfinch [2013]",
			want: folderName{Title: "The Goldfinch", Year: 2013}},
		{name: "paren year", raw: "Spare (2023)",
			want: folderName{Title: "Spare", Year: 2023}},
		{name: "author - year - title", raw: "Prince Harry - 2023 - Spare",
			want: folderName{Title: "Spare", Authors: []string{"Prince Harry"}, Year: 2023}},
		{name: "title that is a year", raw: "1984",
			want: folderName{Title: "1984"}},
		// Tower: "Last, First" authors.
		{name: "last first double dash", raw: "Erikson, Thomas -- Surrounded by Idiots",
			want: folderName{Title: "Surrounded by Idiots", Authors: []string{"Thomas Erikson"}}},
		{name: "author folder matches prefix", raw: "Gabor Mate - In the Realm of Hungry Ghosts", parent: "Mate (Mate), Gabor",
			want: folderName{Title: "In the Realm of Hungry Ghosts", Authors: []string{"Gabor Mate"}}},
		// Audiobookshelf grammar.
		{name: "abs sequence dash", raw: "1 - The Fellowship of the Ring",
			want: folderName{Title: "The Fellowship of the Ring", Sequence: "1"}},
		{name: "abs vol sequence", raw: "Vol. 2 - The Two Towers",
			want: folderName{Title: "The Two Towers", Sequence: "2"}},
		{name: "abs dotted sequence", raw: "3. The Return of the King",
			want: folderName{Title: "The Return of the King", Sequence: "3"}},
		{name: "abs leading year", raw: "1994 - The Return of the King",
			want: folderName{Title: "The Return of the King", Year: 1994}},
		{name: "abs full", raw: "1 - 1954 - The Fellowship of the Ring - Being the First Part {Rob Inglis} [B007978NPG]", tagAuthor: "J.R.R. Tolkien",
			want: folderName{Title: "The Fellowship of the Ring", Subtitle: "Being the First Part", Narrators: []string{"Rob Inglis"}, Sequence: "1", Year: 1954, ASIN: "B007978NPG"}},
		{name: "abs subtitle", raw: "The Way of Kings - The Stormlight Archive", tagAuthor: "Brandon Sanderson",
			want: folderName{Title: "The Way of Kings", Subtitle: "The Stormlight Archive"}},
		{name: "abs narrators", raw: "Good Omens {Martin Jarvis & Stephen Fry}",
			want: folderName{Title: "Good Omens", Narrators: []string{"Martin Jarvis", "Stephen Fry"}}},
		{name: "abs read by", raw: "Dune (Read by Scott Brick)",
			want: folderName{Title: "Dune", Narrators: []string{"Scott Brick"}}},
		{name: "abs two authors", raw: "Terry Pratchett & Neil Gaiman - Good Omens",
			want: folderName{Title: "Good Omens", Authors: []string{"Terry Pratchett", "Neil Gaiman"}}},
		{name: "scene dots", raw: "Some.Book.Title",
			want: folderName{Title: "Some Book Title"}},
		{name: "empty", raw: ".", want: folderName{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parseFolderName(tt.raw, tt.tagAuthor, tt.parent); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("parseFolderName(%q, %q, %q)\n got %+v\nwant %+v", tt.raw, tt.tagAuthor, tt.parent, got, tt.want)
			}
		})
	}
}

// TestFolderGrammarRanksBelowTags pins precedence: the folder fills only what
// tags leave empty, in Parse, ParseMediaFields and MapHydration.
func TestFolderGrammarRanksBelowTags(t *testing.T) {
	const path = "/books/Erikson, Thomas -- Surrounded by Idiots {Sam Devereaux} [B01N2ZZ0YN] (2019)/book.m4b"
	p := New()

	parsed, ok := p.Parse(path, sdk.ParseProbe{})
	if !ok || parsed.Title != "Surrounded by Idiots" || parsed.Year != 2019 || parsed.Hints["asin"] != "B01N2ZZ0YN" {
		t.Fatalf("untagged Parse = %+v, %v", parsed, ok)
	}
	tagged, _ := p.Parse(path, sdk.ParseProbe{Tags: map[string]string{"date": "2017-05-01", "asin": "B000000000"}})
	if tagged.Year != 2017 || tagged.Hints["asin"] != "B000000000" {
		t.Fatalf("tagged Parse year/hints = %d %v, want tag year and tag ASIN", tagged.Year, tagged.Hints)
	}

	if got := p.ParseMediaFields(path, sdk.ParseProbe{}); len(got) != 2 || got[0].Text != "Sam Devereaux" || got[1].Text != "Thomas Erikson" {
		t.Fatalf("untagged ParseMediaFields = %+v", got)
	}
	if got := p.ParseMediaFields(path, sdk.ParseProbe{Tags: map[string]string{"narrator": "Tag Narrator"}}); len(got) != 2 || got[0].Text != "Tag Narrator" || got[1].Text != "Thomas Erikson" {
		t.Fatalf("tagged ParseMediaFields = %+v", got)
	}

	people := func(h Hydration) []string {
		var out []string
		for _, r := range h.Relations {
			if r.From.Kind == KindPerson {
				out = append(out, r.From.Title+"/"+r.Attributes[AttributeRole])
			}
		}
		return out
	}
	if got, want := people(MapHydration(nil, path)), []string{"Thomas Erikson/author", "Sam Devereaux/narrator"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("untagged credits = %v, want %v", got, want)
	}
	if got, want := people(MapHydration(map[string]string{"artist": "Tag Author", "narrator": "Tag Narrator"}, path)), []string{"Tag Author/author", "Tag Narrator/narrator"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("tagged credits = %v, want %v", got, want)
	}

	series := MapHydration(nil, "/books/Empire of Storms [Throne of Glass 5]/book.m4b")
	var found bool
	for _, r := range series.Relations {
		if r.From.Kind == KindSeries {
			found = r.From.Title == "Throne of Glass" && r.Attributes[AttributeSequence] == "5"
		}
	}
	if !found {
		t.Fatalf("folder series missing: %+v", series.Relations)
	}
}
