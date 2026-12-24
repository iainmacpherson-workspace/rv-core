package review

import (
	"slices"
	"strings"

	"znkr.io/diff"
	"znkr.io/diff/textdiff"
)

// A Change is one group of changed lines. The first line of a text is 0, and
// the end is the first line after the group. If the change only adds lines,
// OldStart and OldEnd are equal. If it only deletes lines, NewStart and NewEnd
// are equal.
type Change struct {
	OldStart, OldEnd int
	NewStart, NewEnd int
}

// Lines splits a text into lines. Each line ends with LF, even if the text has
// CRLF or no newline at the end, because the review ignores these differences.
func Lines(text []byte) []string {
	s := strings.ReplaceAll(string(text), "\r\n", "\n")
	if s != "" && !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	return slices.Collect(strings.Lines(s))
}

// Changes compares two texts. An added block of code begins at the block, and
// not at the end of the block before it.
func Changes(before, after []string) []Change {
	var changes []Change
	x, y := strings.Join(before, ""), strings.Join(after, "")
	for _, h := range textdiff.Hunks(x, y, diff.Context(0), textdiff.IndentHeuristic()) {
		changes = append(changes, Change{h.LineNoX, h.EndLineNoX, h.LineNoY, h.EndLineNoY})
	}
	return changes
}

// splice returns a copy of lines in which the replacement is in place of the
// lines from start to end.
func splice(lines []string, start, end int, replacement []string) []string {
	return slices.Concat(lines[:start], replacement, lines[end:])
}

// follow returns where the lines from start to end are after the edits. If the
// range is empty and the edits put one of the texts there, it returns the lines
// of that text. The edits lead to the text post.
func follow(start, end int, edits []Change, post []string, texts ...[]string) (newStart, newEnd int) {
	for _, e := range edits {
		if start == end && e.OldStart == start && e.OldEnd == start {
			for _, text := range texts {
				if slices.Equal(post[e.NewStart:e.NewEnd], text) {
					return e.NewStart, e.NewEnd
				}
			}
		}
	}
	return move(start, end, edits)
}

// move returns where the lines from start to end are after the edits. If an
// edit adds lines directly above or below, they do not belong to the result. If
// an edit adds lines at an empty range, the range stays above them.
func move(start, end int, edits []Change) (newStart, newEnd int) {
	newStart, newEnd = start, end
	for _, e := range edits {
		if e.OldStart >= end {
			break // the edit is below, or at the place of an empty range
		}
		added := e.NewEnd - e.NewStart
		delta := added - (e.OldEnd - e.OldStart)
		// If an edit has lines inside and outside the range, those outside are
		// its first and its last lines.
		if e.OldEnd <= start {
			newStart += delta
		} else if e.OldStart < start {
			newStart = e.NewStart + min(start-e.OldStart, added)
		}
		if e.OldEnd <= end {
			newEnd += delta
		} else {
			newEnd = e.NewEnd - min(e.OldEnd-end, added)
		}
	}
	if start == end {
		return newStart, newStart
	}
	return newStart, max(newStart, newEnd)
}
