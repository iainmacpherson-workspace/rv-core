// Package review holds the review of the agent's changes: what is open, what
// the user decided, and the feedback for the agent. It works only with texts in
// memory.
package review

import (
	"cmp"
	"errors"
	"maps"
	"slices"
)

// The paths in a Review are relative to the project and use "/".
type Review struct {
	// Working means that the agent works, so the review is read-only.
	Working bool

	// Only JSON needs these names to begin with a capital letter.
	Files  map[string]*file
	LastID int
}

type file struct {
	Reviewing bool // the agent edits the file, or it has open changes
	Created   bool
	Current   []string     // the file as rv last read it
	Changes   []OpenChange // in line order
	Comments  []*comment
	Decisions []*decision
}

// An OpenChange is a change that still needs a decision of the user. Its lines
// in the file are from Start to End, counted from 0. End is the first line
// after the change. If the agent only deleted lines, Start and End are equal.
type OpenChange struct {
	ID         int
	Start, End int
	Old, New   []string
	Reason     string
}

// A Comment belongs to the lines from Start to End, counted from 0. End is the
// first line after the comment.
type Comment struct {
	Start, End int
	Text       string
}

type comment struct {
	Comment
	Code    []string
	Deleted []string // for a comment on a deletion, the lines that the agent deleted
}

// decision is a change that the user decided about, and that the agent does not
// know about yet. The text that is there now shows what the user decided.
type decision struct {
	Start, End      int      // lines in the file now
	Old, Agent, Now []string // the text before the agent's change, the agent's text, and the text now
	Reason          string
	Accepted        bool // the user accepted the change, so it does not open again
	Removed         bool // the user deleted a new file, which can be empty
}

// accepted reports whether the agent's text is still there.
func (d *decision) accepted() bool { return slices.Equal(d.Now, d.Agent) && !d.Removed }

// reverted reports whether the old text is back.
func (d *decision) reverted() bool { return slices.Equal(d.Now, d.Old) || d.Removed }

// A Replacement puts old text back: it replaces the lines from Start to End, or
// deletes the file.
type Replacement struct {
	Path       string
	Delete     bool
	Start, End int
	Lines      []string
}

// New returns an empty review.
func New() *Review {
	return &Review{Files: map[string]*file{}}
}

// Paths returns the files in the review, in alphabetical order.
func (r *Review) Paths() []string {
	return slices.Sorted(maps.Keys(r.Files))
}

// Has reports whether a file is in the review.
func (r *Review) Has(path string) bool { return r.Files[path] != nil }

// Remove removes a file from the review.
func (r *Review) Remove(path string) { delete(r.Files, path) }

// File returns the open changes and the comments of a file, and whether the
// agent created it.
func (r *Review) File(path string) (changes []OpenChange, comments []Comment, created bool) {
	f := r.Files[path]
	if f == nil {
		return nil, nil, false
	}
	for _, c := range f.Comments {
		comments = append(comments, c.Comment)
	}
	return slices.Clone(f.Changes), comments, f.Created
}

// original returns the text without the open changes.
func (f *file) original() []string {
	text := f.Current
	for _, c := range slices.Backward(f.Changes) {
		text = splice(text, c.Start, c.End, c.Old)
	}
	return text
}

// BeforeEdit records a file just before the agent edits it. If the file is
// already under review, it does nothing. text is nil if the file does not
// exist.
func (r *Review) BeforeEdit(path string, text []byte) {
	f := r.Files[path]
	switch {
	case f == nil:
		f = &file{Current: Lines(text)}
	case f.Reviewing:
		return
	default:
		r.Saved(path, text) // the text can be different if only decisions are left
	}
	f.Reviewing, f.Created = true, text == nil
	r.Files[path] = f
}

// Stopped compares a file with its original after the agent stopped. text is
// nil if the file does not exist.
func (r *Review) Stopped(path string, text []byte) {
	f := r.Files[path]
	if f == nil {
		return
	}
	original, post := f.original(), Lines(text)
	edits := Changes(f.Current, post) // the agent's edits in this turn
	for _, d := range f.Decisions {
		d.Start, d.End = move(d.Start, d.End, edits)
	}
	for _, c := range f.Comments {
		c.Start, c.End = move(c.Start, c.End, edits)
	}
	f.Current = post

	f.Changes = nil
	if f.Reviewing {
		changes := Changes(original, post)
		if f.Created && text != nil && len(post) == 0 {
			changes = []Change{{}} // an empty new file
		}
		for _, c := range changes {
			r.LastID++
			f.Changes = append(f.Changes, OpenChange{
				ID:    r.LastID,
				Start: c.NewStart, End: c.NewEnd,
				Old: original[c.OldStart:c.OldEnd], New: post[c.NewStart:c.NewEnd],
			})
		}
	}
	r.finish(path)
}

// Saved updates the review after the user saved or deleted a file. text is nil
// if the file does not exist any more.
//
// The user's edits are not in the review. If the old text of a change is back,
// the user reverted it. If the user edited its lines in a different way, the
// change is not open any more. If the agent's text is back after that, the
// change is open again, unless the user accepted it. All other changes stay,
// and move to their new lines.
func (r *Review) Saved(path string, text []byte) {
	f := r.Files[path]
	if f == nil {
		return
	}
	post := Lines(text)
	edits := f.userEdits(post)
	removedNew := f.Created && text == nil

	var open []OpenChange
	var decisions []*decision
	for _, d := range f.Decisions {
		d.Start, d.End = follow(d.Start, d.End, edits, post, d.Old, d.Agent)
		d.Now = post[d.Start:d.End]
		d.Removed = d.Removed && text == nil
		if d.accepted() && !d.Accepted {
			r.LastID++
			open = append(open, OpenChange{ID: r.LastID, Start: d.Start, End: d.End, Old: d.Old, New: d.Agent})
		} else {
			decisions = append(decisions, d)
		}
	}
	f.Decisions = decisions
	for _, c := range f.Comments {
		c.Start, c.End = follow(c.Start, c.End, edits, post, c.Deleted)
		c.Code = post[c.Start:c.End]
	}
	last := 0 // the end of the previous change
	for _, c := range f.Changes {
		start, end := follow(c.Start, c.End, edits, post, c.Old)
		c.Start, c.End = max(start, last), max(end, last)
		last = c.End
		now := post[c.Start:c.End]
		if slices.Equal(now, c.New) && !removedNew {
			open = append(open, c)
			continue
		}
		f.Decisions = append(f.Decisions, &decision{
			Start: c.Start, End: c.End, Old: c.Old, Agent: c.New, Now: now,
			Reason: c.Reason, Removed: removedNew,
		})
	}
	slices.SortStableFunc(open, func(a, b OpenChange) int { return cmp.Compare(a.Start, b.Start) })
	f.Changes, f.Current = open, post
	f.Reviewing = f.Reviewing || len(open) > 0
	r.finish(path)
}

// userEdits compares the file in memory with the saved file. If the save only
// reverts one change, or undoes a revert, the edit is known. If the file has
// equal lines, a comparison could find a different place for it.
func (f *file) userEdits(post []string) []Change {
	only := func(start, end int, text []string) bool {
		return slices.Equal(post, splice(f.Current, start, end, text))
	}
	for _, c := range f.Changes {
		if only(c.Start, c.End, c.Old) {
			return []Change{{c.Start, c.End, c.Start, c.Start + len(c.Old)}}
		}
	}
	for _, d := range f.Decisions {
		if d.reverted() && only(d.Start, d.End, d.Agent) {
			return []Change{{d.Start, d.End, d.Start, d.Start + len(d.Agent)}}
		}
	}
	return Changes(f.Current, post)
}

// Accept removes a change from the review, and the agent's text stays. It
// returns the file of the change, and whether the change exists.
func (r *Review) Accept(id int) (path string, ok bool) {
	path, i := r.find(id)
	if i < 0 {
		return "", false
	}
	f := r.Files[path]
	c := f.Changes[i]
	f.Changes = slices.Delete(f.Changes, i, i+1)
	f.Decisions = append(f.Decisions, &decision{Start: c.Start, End: c.End, Old: c.Old, Agent: c.New, Now: c.New, Accepted: true})
	r.finish(path)
	return path, true
}

// Revert returns how to put the old text back, and whether the change exists.
// The change stays in the review until Saved gets the old text.
func (r *Review) Revert(id int, reason string) (Replacement, bool) {
	path, i := r.find(id)
	if i < 0 {
		return Replacement{}, false
	}
	f := r.Files[path]
	c := &f.Changes[i]
	c.Reason = reason
	return Replacement{
		Path:   path,
		Delete: f.Created && len(f.original()) == 0, // if the user added lines, they stay
		Start:  c.Start,
		End:    c.End,
		Lines:  c.Old,
	}, true
}

// deletedAt returns the lines of an open change that only deletes lines, or nil
// if there is no such change at this place.
func (f *file) deletedAt(line int) []string {
	for _, c := range f.Changes {
		if c.Start == line && c.End == line && len(c.Old) > 0 {
			return c.Old
		}
	}
	return nil
}

// Comment adds, changes or deletes a comment. An empty text deletes it. The
// file does not have to be in the review. An empty range is a comment on the
// lines that the agent deleted there.
func (r *Review) Comment(path string, content []byte, start, end int, text string) error {
	f := r.Files[path]
	if f == nil {
		f = &file{Current: Lines(content)}
	}
	i := slices.IndexFunc(f.Comments, func(c *comment) bool {
		return c.Start == start && c.End == end
	})
	var deleted []string
	if start == end {
		deleted = f.deletedAt(start)
	}
	switch {
	case i >= 0 && text == "":
		f.Comments = slices.Delete(f.Comments, i, i+1)
		r.prune(path)
	case i >= 0:
		f.Comments[i].Text = text
	case text == "":
		// There is nothing to delete.
	case start < 0 || end > len(f.Current) || start >= end && deleted == nil:
		return errors.New("the comment has no lines in the file")
	default:
		f.Comments = append(f.Comments, &comment{
			Comment: Comment{start, end, text},
			Code:    f.Current[start:end],
			Deleted: deleted,
		})
		r.Files[path] = f
	}
	return nil
}

// Received removes the comments and decisions that the agent has now, and
// closes the review.
func (r *Review) Received() {
	r.Working = true
	for path, f := range r.Files {
		f.Comments, f.Decisions = nil, nil
		r.prune(path)
	}
}

// find returns the file of an open change and its index there. If the change
// does not exist, the index is -1.
func (r *Review) find(id int) (path string, i int) {
	for path, f := range r.Files {
		for i, c := range f.Changes {
			if c.ID == id {
				return path, i
			}
		}
	}
	return "", -1
}

// finish ends the review of a file if it has no open changes. Created stays,
// because a change can open again.
func (r *Review) finish(path string) {
	f := r.Files[path]
	if len(f.Changes) == 0 {
		f.Reviewing = false
	}
	r.prune(path)
}

// prune removes a file from the review if nothing is left in it.
func (r *Review) prune(path string) {
	f := r.Files[path]
	if !f.Reviewing && len(f.Comments) == 0 && len(f.Decisions) == 0 {
		delete(r.Files, path)
	}
}
