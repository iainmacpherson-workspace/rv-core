// Package review holds the review of Claude's changes: the open changes, the
// user's comments and decisions, and the feedback for Claude. It works only
// with texts in memory.
package review

import (
	"errors"
	"maps"
	"slices"
)

// A Review is the review of one project. Paths are relative to the project and
// use "/".
type Review struct {
	// Working means that Claude works, so the review is read-only.
	Working bool

	// These are exported only for the review file, like the fields below.
	Files  map[string]*file
	LastID int
}

type file struct {
	Reviewing bool         // Claude edits the file, or it has open changes
	Created   bool         // the file did not exist before the review
	Current   []string     // the file as rv last read it
	Changes   []OpenChange // in line order
	Comments  []*comment
	Decisions []*decision
}

// An OpenChange is a change that the user has not accepted, edited or reverted.
// Its lines in the file are from Start to End, counted from 0. End is the first
// line after the change. If Claude only deleted lines, Start and End are equal.
type OpenChange struct {
	ID         int
	Start, End int
	Old, New   []string
	Reason     string // why the user reverts the change
}

// A Comment belongs to the lines from Start to End, counted from 0. End is the
// first line after the comment.
type Comment struct {
	Start, End int
	Text       string
}

type comment struct {
	Comment
	Code []string // the commented lines
}

// decision is a change that is not open any more, but that Claude has not
// heard about. Which text is there now says what the user decided.
type decision struct {
	Start, End       int      // lines in the file now
	Old, Claude, Now []string // the text before Claude's change, Claude's text, and the text now
	Reason           string   // why the user reverted the change
	Removed          bool     // the user deleted a new file, which can be empty
}

func (d *decision) accepted() bool { return slices.Equal(d.Now, d.Claude) && !d.Removed }
func (d *decision) reverted() bool { return slices.Equal(d.Now, d.Old) || d.Removed }

// A Replacement is what the editor must do for a revert: replace the lines
// from Start to End, or delete the file.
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

// Remove forgets a file, because it cannot be reviewed.
func (r *Review) Remove(path string) { delete(r.Files, path) }

// File returns the open changes and the comments of a file, and whether Claude
// created it.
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

// BeforeEdit records a file just before Claude edits it. If the file is already
// under review, it does nothing. text is nil if the file does not exist.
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

// Stopped compares a file with its original after Claude stopped. text is nil
// if the file does not exist.
func (r *Review) Stopped(path string, text []byte) {
	f := r.Files[path]
	if f == nil {
		return
	}
	original, post := f.original(), Lines(text)
	edits := Changes(f.Current, post) // Claude's edits in this turn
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
// The user's edits are not in the review. A change is reverted if its old text
// is back, and accepted if the user edited its lines in another way. All other
// changes stay, and move to their new lines.
func (r *Review) Saved(path string, text []byte) {
	f := r.Files[path]
	if f == nil {
		return
	}
	post := Lines(text)
	edits := f.userEdits(post)
	removedNew := f.Created && text == nil

	for _, d := range f.Decisions {
		d.Start, d.End = follow(d.Start, d.End, edits, post, d.Old, d.Claude)
		d.Now = post[d.Start:d.End]
	}
	for _, c := range f.Comments {
		c.Start, c.End = move(c.Start, c.End, edits)
		c.Code = post[c.Start:c.End]
	}
	var open []OpenChange
	last := 0 // the end of the change before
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
			Start: c.Start, End: c.End, Old: c.Old, Claude: c.New, Now: now,
			Reason: c.Reason, Removed: removedNew,
		})
	}
	f.Changes, f.Current = open, post
	r.finish(path)
}

// userEdits compares the file in memory with the saved file. If the save only
// reverts one change, or undoes a revert, the edit is known. A comparison could
// find another place for it if the file has identical lines.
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
		if d.reverted() && only(d.Start, d.End, d.Claude) {
			return []Change{{d.Start, d.End, d.Start, d.Start + len(d.Claude)}}
		}
	}
	return Changes(f.Current, post)
}

// Accept removes a change from the review, because Claude's text is correct. It
// returns the file of the change, and whether the change exists.
func (r *Review) Accept(id int) (path string, ok bool) {
	path, i := r.find(id)
	if i < 0 {
		return "", false
	}
	f := r.Files[path]
	c := f.Changes[i]
	f.Changes = slices.Delete(f.Changes, i, i+1)
	f.Decisions = append(f.Decisions, &decision{Start: c.Start, End: c.End, Old: c.Old, Claude: c.New, Now: c.New})
	r.finish(path)
	return path, true
}

// Revert returns what the editor must do to put the old text back. The change
// stays in the review until the editor has saved the file. Revert reports
// whether the change exists.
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

// Comment adds a comment to the lines from start to end. If these lines
// already have a comment, the text replaces it. An empty text deletes it. The
// file does not have to be in the review.
func (r *Review) Comment(path string, content []byte, start, end int, text string) error {
	f := r.Files[path]
	if f == nil {
		f = &file{Current: Lines(content)}
	}
	i := slices.IndexFunc(f.Comments, func(c *comment) bool {
		return c.Start == start && c.End == end
	})
	switch {
	case i >= 0 && text == "":
		f.Comments = slices.Delete(f.Comments, i, i+1)
		r.prune(path)
	case i >= 0:
		f.Comments[i].Text = text
	case text == "":
		// There is nothing to delete.
	case start < 0 || start >= end || end > len(f.Current):
		return errors.New("the comment has no lines in the file")
	default:
		f.Comments = append(f.Comments, &comment{
			Comment: Comment{start, end, text},
			Code:    f.Current[start:end],
		})
		r.Files[path] = f
	}
	return nil
}

// Received removes all comments and decisions, because Claude has them now and
// starts to work.
func (r *Review) Received() {
	r.Working = true
	for path, f := range r.Files {
		f.Comments, f.Decisions = nil, nil
		r.prune(path)
	}
}

// find returns the file of an open change and its index there, or -1.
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

// finish ends the review of a file without open changes.
func (r *Review) finish(path string) {
	f := r.Files[path]
	if len(f.Changes) == 0 {
		f.Reviewing, f.Created = false, false
	}
	r.prune(path)
}

// prune forgets a file that has nothing left for the user or for Claude.
func (r *Review) prune(path string) {
	f := r.Files[path]
	if !f.Reviewing && len(f.Comments) == 0 && len(f.Decisions) == 0 {
		delete(r.Files, path)
	}
}
