package review

import (
	"cmp"
	"encoding/xml"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"znkr.io/diff/textdiff"
)

// Counts is the number of comments and decisions in the feedback.
type Counts struct {
	Comments, Reverted, Edited, Accepted int
}

type xmlReview struct {
	XMLName xml.Name  `xml:"review"`
	Files   []xmlFile `xml:"file"`
}

type xmlFile struct {
	Path     string `xml:"path,attr"`
	Elements []xmlElement
}

type xmlElement struct {
	XMLName xml.Name
	Lines   string `xml:"lines,attr"`
	Code    *cdata `xml:"code"`
	Text    *cdata `xml:"text"`
	Diff    *cdata `xml:"diff"`
	Reason  *cdata `xml:"reason"`

	start int
}

type cdata struct {
	Text string `xml:",cdata"`
}

// Feedback returns the XML for Claude: all comments and decisions that Claude
// has not received, and the open changes.
func (r *Review) Feedback() ([]byte, Counts, error) {
	var review xmlReview
	var counts Counts
	for _, path := range r.Paths() {
		f := r.Files[path]
		var elements []xmlElement
		add := func(name string, start, end int, e xmlElement) {
			e.XMLName.Local = name
			e.Lines = lineRange(start, end)
			e.start = start
			elements = append(elements, e)
		}
		for _, c := range f.Comments {
			counts.Comments++
			add("comment", c.Start, c.End, xmlElement{
				Code: &cdata{strings.Join(c.Code, "")},
				Text: &cdata{c.Text},
			})
		}
		for _, d := range f.Decisions {
			switch {
			case d.accepted():
				counts.Accepted++
				add("accepted", d.Start, d.End, xmlElement{})
			case d.reverted():
				counts.Reverted++
				e := xmlElement{Diff: f.patch(d, d.Old, d.Claude)}
				if d.Reason != "" {
					e.Reason = &cdata{d.Reason}
				}
				add("reverted", d.Start, d.End, e)
			default:
				counts.Edited++
				add("edited", d.Start, d.End, xmlElement{Diff: f.patch(d, d.Claude, d.Now)})
			}
		}
		for _, c := range f.Changes {
			add("open", c.Start, c.End, xmlElement{})
		}
		if len(elements) > 0 {
			slices.SortStableFunc(elements, func(a, b xmlElement) int { return cmp.Compare(a.start, b.start) })
			review.Files = append(review.Files, xmlFile{path, elements})
		}
	}
	text, err := xml.MarshalIndent(review, "", "  ")
	if err != nil {
		return nil, Counts{}, fmt.Errorf("write feedback: %w", err)
	}
	return append(text, '\n'), counts, nil
}

// patch returns a unified diff between two texts at the place of a decision.
func (f *file) patch(d *decision, before, after []string) *cdata {
	x := splice(f.Current, d.Start, d.End, before)
	y := splice(f.Current, d.Start, d.End, after)
	return &cdata{textdiff.Unified(strings.Join(x, ""), strings.Join(y, ""))}
}

// lineRange returns lines counted from 1, for example "12" or "12-18". For an
// empty range it returns the line just before that place, which is 0 at the
// start of the file.
func lineRange(start, end int) string {
	if end-start <= 1 {
		return strconv.Itoa(end)
	}
	return fmt.Sprintf("%d-%d", start+1, end)
}
