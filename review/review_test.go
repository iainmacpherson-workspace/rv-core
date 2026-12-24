package review_test

import (
	"encoding/xml"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"rv/review"
)

// session plays Claude, the user and the disk for one file.
type session struct {
	t    *testing.T
	r    *review.Review
	text string // the file on disk, without line endings changed
}

const path = "f.txt"

// edited returns a session in which Claude changed the file.
func edited(t *testing.T, before, after string) *session {
	s := &session{t, review.New(), before}
	s.claude(after)
	return s
}

func (s *session) claude(after string) {
	s.r.BeforeEdit(path, []byte(s.text))
	s.text = after
	s.r.Stopped(path, []byte(after))
}

func (s *session) save(text string) {
	s.text = text
	s.r.Saved(path, []byte(text))
}

// change finds the open change that has a line in its old or new text.
func (s *session) change(line string) review.OpenChange {
	s.t.Helper()
	changes, _, _ := s.r.File(path)
	for _, c := range changes {
		if slices.Contains(c.Old, line+"\n") || slices.Contains(c.New, line+"\n") {
			return c
		}
	}
	s.t.Fatalf("no change with the line %q in\n%s", line, s.view())
	panic("unreachable")
}

func (s *session) accept(line string) {
	s.t.Helper()
	s.r.Accept(s.change(line).ID)
}

func (s *session) revert(line, reason string) {
	s.t.Helper()
	s.revertID(s.change(line).ID, reason)
}

// revertID does what an editor does: it replaces the lines and saves.
func (s *session) revertID(id int, reason string) {
	rep, _ := s.r.Revert(id, reason)
	lines := split(s.text)
	s.save(strings.Join(slices.Concat(lines[:rep.Start], rep.Lines, lines[rep.End:]), ""))
}

// view shows the review like a diff: "-" is old text, "+" is Claude's text.
func (s *session) view() string {
	var b strings.Builder
	lines := split(s.text)
	next := 0
	changes, _, _ := s.r.File(path)
	for _, c := range changes {
		for ; next < c.Start; next++ {
			b.WriteString(" " + lines[next])
		}
		for _, l := range c.Old {
			b.WriteString("-" + l)
		}
		for ; next < c.End; next++ {
			b.WriteString("+" + lines[next])
		}
	}
	for ; next < len(lines); next++ {
		b.WriteString(" " + lines[next])
	}
	return b.String()
}

func (s *session) wantView(want string) {
	s.t.Helper()
	if got := s.view(); got != want {
		s.t.Errorf("the review is\n%s\nwant\n%s", got, want)
	}
}

// feedback shows what Claude gets, one line for each element: the kind, the
// lines, the changed lines of the diff, and what the user wrote.
func (s *session) feedback() []string {
	s.t.Helper()
	data, _, err := s.r.Feedback()
	if err != nil {
		s.t.Fatal(err)
	}
	var doc struct {
		Files []struct {
			Elements []struct {
				XMLName xml.Name
				Lines   string `xml:"lines,attr"`
				Code    string `xml:"code"`
				Text    string `xml:"text"`
				Diff    string `xml:"diff"`
				Reason  string `xml:"reason"`
			} `xml:",any"`
		} `xml:"file"`
	}
	if err := xml.Unmarshal(data, &doc); err != nil {
		s.t.Fatalf("not valid XML: %v\n%s", err, data)
	}
	var all []string
	for _, f := range doc.Files {
		for _, e := range f.Elements {
			words := []string{e.XMLName.Local, e.Lines}
			for l := range strings.Lines(e.Diff) {
				if l[0] == '-' || l[0] == '+' {
					words = append(words, strings.TrimSpace(l))
				}
			}
			for _, w := range []string{strings.ReplaceAll(e.Code, "\n", "/"), e.Text, e.Reason} {
				if w != "" {
					words = append(words, fmt.Sprintf("%q", w))
				}
			}
			all = append(all, strings.Join(words, " "))
		}
	}
	return all
}

func (s *session) wantFeedback(want ...string) {
	s.t.Helper()
	if got := s.feedback(); !slices.Equal(got, want) {
		s.t.Errorf("the feedback is\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func split(text string) []string { return slices.Collect(strings.Lines(text)) }

func TestWhatIsAChange(t *testing.T) {
	tests := []struct{ name, before, after, want string }{
		{"changed line", "a\nb\nc\n", "a\nB\nc\n", " a\n-b\n+B\n c\n"},
		{"added line", "a\nb\n", "a\nx\nb\n", " a\n+x\n b\n"},
		{"deleted line", "a\nb\nc\n", "a\nc\n", " a\n-b\n c\n"},
		{"one unchanged line between two changes", "a\nb\nc\n", "A\nb\nC\n", "-a\n+A\n b\n-c\n+C\n"},
		{"a block after a similar block", "if a {\n\ta()\n}\nreturn\n", "if a {\n\ta()\n}\nif b {\n\tb()\n}\nreturn\n",
			" if a {\n \ta()\n }\n+if b {\n+\tb()\n+}\n return\n"},
		{"line endings and a line", "a\r\nb\r\nc\r\n", "a\nB\nc\n", " a\n-b\n+B\n c\n"},
		{"only the newline at the end", "a\nb\n", "a\nb", " a\n b"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			edited(t, tt.before, tt.after).wantView(tt.want)
		})
	}
}

// The user's own edits do not appear in the review, and do not decide about a
// change unless they are in its lines.
func TestUserEditsAFile(t *testing.T) {
	const before, after = "a\nb\nc\nd\ne\n", "a\nb\nC\nd\ne\n"
	tests := []struct{ name, before, claude, user, want string }{
		{"no edit", before, after, after, " a\n b\n-c\n+C\n d\n e\n"},
		{"line above", before, after, "a\nB\nC\nd\ne\n", " a\n B\n-c\n+C\n d\n e\n"},
		{"line below", before, after, "a\nb\nC\nD\ne\n", " a\n b\n-c\n+C\n D\n e\n"},
		{"lines above and below", before, after, "a\nB\nC\nD\ne\n", " a\n B\n-c\n+C\n D\n e\n"},
		{"new line directly above", before, after, "a\nb\nx\nC\nd\ne\n", " a\n b\n x\n-c\n+C\n d\n e\n"},
		{"new line directly below", before, after, "a\nb\nC\nx\nd\ne\n", " a\n b\n-c\n+C\n x\n d\n e\n"},
		{"lines above deleted", before, after, "C\nd\ne\n", "-c\n+C\n d\n e\n"},
		{"next to deleted lines", before, "a\nb\nd\ne\n", "a\nB\nX\nD\ne\n", " a\n B\n-c\n X\n D\n e\n"},
		{"the editor adds the newline at the end", "a\nb\n", "a\nB", "a\nB\n", " a\n-b\n+B\n"},

		{"the changed line", before, after, "a\nb\nX\nd\ne\n", " a\n b\n X\n d\n e\n"},
		{"one line of a change", before, "a\nB\nC\nD\ne\n", "a\nB\nX\nD\ne\n", " a\n B\n X\n D\n e\n"},
		{"new line inside a change", before, "a\nB\nC\nd\ne\n", "a\nB\nx\nC\nd\ne\n", " a\n B\n x\n C\n d\n e\n"},
		{"one of two changes", before, "A\nb\nc\nd\nE\n", "X\nb\nc\nd\nE\n", " X\n b\n c\n d\n-e\n+E\n"},
		{"one line for the whole block", before, after, "a\nX\ne\n", " a\n X\n e\n"},
		{"new text for deleted lines", before, "a\nb\ne\n", "a\nb\nX\ne\n", " a\n b\n-c\n-d\n X\n e\n"},
		{"old text typed back", before, after, before, " a\n b\n c\n d\n e\n"},
		{"deleted lines typed back", before, "a\nb\ne\n", "A\nb\nc\nd\ne\n", " A\n b\n c\n d\n e\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := edited(t, tt.before, tt.claude)
			s.save(tt.user)
			s.wantView(tt.want)
		})
	}
}

func TestFeedback(t *testing.T) {
	s := edited(t, "a\nb\nc\nd\ne\nf\ng\nh\ni\n", "a\nB\nc\nD\ne\nF\ng\nH\ni\n")
	s.accept("B")
	s.revert("D", "not needed")
	if err := s.r.Comment(path, nil, 7, 9, "Why?"); err != nil {
		t.Fatal(err)
	}
	s.save("new\na\nB\nc\nd\ne\nX\ng\nH\nI\n")
	s.wantFeedback(
		`accepted 3`,
		`reverted 5 -d +D "not needed"`,
		`edited 7 -F +X`,
		`comment 9-10 "H/I/" "Why?"`,
		`open 9`,
	)
	if _, counts, _ := s.r.Feedback(); counts != (review.Counts{Comments: 1, Reverted: 1, Edited: 1, Accepted: 1}) {
		t.Errorf("got %+v", counts)
	}

	s.r.Received()
	s.wantFeedback(`open 9`)
}

func TestFeedbackAfterMoreEdits(t *testing.T) {
	tests := []struct {
		name string
		do   func(s *session)
		want string
	}{
		{"the user saves twice", func(s *session) { s.save("a\nX\nc\n"); s.save("a\nXY\nc\n") }, `edited 2 -B +XY`},
		{"the user also edits the lines around it", func(s *session) { s.save("A\nX\nY\nC\n") }, `edited 2-3 -B +X +Y`},
		{"the user edits an accepted change", func(s *session) { s.accept("B"); s.save("a\nX\nc\n") }, `edited 2 -B +X`},
		{"the user adds lines above", func(s *session) { s.accept("B"); s.save("x\ny\na\nB\nc\n") }, `accepted 4`},
		{"the user types the old text", func(s *session) { s.save("a\nb\nc\n") }, `reverted 2 -b +B`},
		{"the user undoes a revert", func(s *session) { s.revert("B", "x"); s.save("a\nB\nc\n") }, `accepted 2`},
		{"the user reverts by hand after accept", func(s *session) { s.accept("B"); s.save("a\nb\nc\n") }, `reverted 2 -b +B`},
		{"a formatter runs during a revert", func(s *session) { s.r.Revert(s.change("B").ID, "x"); s.save("a\nb\n  c\n") }, `reverted 2 -b +B "x"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := edited(t, "a\nb\nc\n", "a\nB\nc\n")
			tt.do(s)
			s.wantFeedback(tt.want)
		})
	}
}

func TestUndoOfARevertWithoutOldText(t *testing.T) {
	added := edited(t, "a\nc\n", "a\nB\nc\n")
	added.revert("B", "x")
	added.wantFeedback(`reverted 1 +B "x"`)
	added.save("a\nB\nc\n")
	added.wantFeedback(`accepted 2`)

	deleted := edited(t, "a\nb\nc\n", "a\nc\n")
	deleted.revert("b", "x")
	deleted.wantFeedback(`reverted 2 -b "x"`)
	deleted.save("a\nc\n")
	deleted.wantFeedback(`accepted 1`)
}

// The text comes back at its place, also if it could belong to an equal line.
func TestUndoOfARevertWithEqualLines(t *testing.T) {
	s := edited(t, "b\na\na\n", "c\nb\nb\na\n")
	s.revert("a", "")
	s.save("c\nb\nb\na\n")
	s.wantFeedback("open 1-2", "accepted 3")
}

func TestClaudeWorksAgain(t *testing.T) {
	s := edited(t, "a\nb\nc\n", "A\nb\nc\n")
	s.claude("A\nb\nC\n")
	s.claude("AA\nb\nC\n") // still compared with the first text
	s.wantView("-a\n+AA\n b\n-c\n+C\n")

	s.accept("AA")
	s.claude("AAA\nb\nC\n") // an accepted text is the new start
	s.wantView("-AA\n+AAA\n b\n-c\n+C\n")

	s.claude("AA\nb\nc\n")
	s.wantView(" AA\n b\n c\n")
}

// The old lines come back in their order, also if nothing is left between them.
func TestRevertOfTwoDeletions(t *testing.T) {
	s := edited(t, "a\nb\nc\nd\ne\n", "a\nc\ne\n")
	s.save("a\ne\n")
	s.revert("b", "")
	s.revert("d", "")
	s.wantView(" a\n b\n d\n e\n")
}

// Between a review and Claude's next edit, a file can change without rv, for
// example if the user switches to another branch.
func TestFileChangesAfterItsReview(t *testing.T) {
	s := edited(t, "a\nb\n", "A\nb\n")
	s.accept("A")
	s.text = "new\nA\nb\n"
	s.claude("new\nA\nB\n")
	s.wantView(" new\n A\n-b\n+B\n")
	s.wantFeedback(`accepted 2`, `open 3`)
}

func TestComments(t *testing.T) {
	s := edited(t, "a\nb\nc\nd\n", "a\nb\nC\nd\n")
	want := func(want ...review.Comment) {
		t.Helper()
		if _, got, _ := s.r.File(path); !slices.Equal(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	}
	add := func(start, end int, text string) error { return s.r.Comment(path, nil, start, end, text) }

	if add(1, 1, "x") == nil || add(3, 5, "x") == nil {
		t.Error("a comment without lines is no error")
	}
	add(0, 1, "one")
	add(1, 3, "two")
	add(1, 3, "two, changed")
	add(0, 1, "") // delete
	want(review.Comment{Start: 1, End: 3, Text: "two, changed"})

	s.save("new\na\nb\nC\nd\n") // moves with its lines
	s.save("new\na\nB\nC\nd\n") // stays if the user edits them
	want(review.Comment{Start: 2, End: 4, Text: "two, changed"})
	s.claude("x\nnew\na\nB\nC\nd\n")
	want(review.Comment{Start: 3, End: 5, Text: "two, changed"})
}

// With many identical lines there is more than one way to compare two texts.
// Each action must still decide about one change, and reverts must give the old
// text back.
func TestRandomDecisions(t *testing.T) {
	for seed := range uint64(20000) {
		rnd := rand.New(rand.NewPCG(seed, 0))
		text := func() string {
			var b strings.Builder
			for range rnd.IntN(12) {
				b.WriteString([]string{"a\n", "b\n", "}\n", "\n"}[rnd.IntN(4)])
			}
			return b.String()
		}
		original := text()
		s := edited(t, original, text())
		var want review.Counts
		for changes, _, _ := s.r.File(path); len(changes) > 0; changes, _, _ = s.r.File(path) {
			id := changes[rnd.IntN(len(changes))].ID
			if seed%2 == 0 && rnd.IntN(2) == 0 {
				want.Accepted++
				s.r.Accept(id)
			} else {
				want.Reverted++
				s.revertID(id, "")
			}
			if left, _, _ := s.r.File(path); len(left) != len(changes)-1 {
				t.Fatalf("seed %d: an action changed another change", seed)
			}
		}
		if want.Accepted == 0 && s.text != original {
			t.Fatalf("seed %d: after all reverts the file is %q, want %q", seed, s.text, original)
		}
		if _, got, _ := s.r.Feedback(); got != want {
			t.Fatalf("seed %d: got %+v, want %+v", seed, got, want)
		}
	}
}
