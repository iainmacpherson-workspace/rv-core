package serve

// The messages between rv and the editor. rv decides what the review means. The
// editor only shows it, and sends what the user does.
//
// rv is a language server on stdin and stdout, with these messages of its own:
//
//	to the editor (notifications, each with the complete state)
//	  rv/changes  the open changes and the comments of one file
//	  rv/status   if the agent works, and the files that rv cannot review. It comes
//	              after the changes that belong to it
//	to rv (requests)
//	  rv/accept   accept a change
//	  rv/revert   revert a change, with an optional reason
//	  rv/comment  add, change or delete the comment of a range
//	  rv/submit   give the agent the feedback
//
// Ranges are whole lines. The line numbers belong to the saved file, so a file
// must have no unsaved edits before a revert. For a revert, rv sends
// workspace/applyEdit, and the editor must then save the file.
//
// If a change only deletes lines, its range is empty. A comment on the deleted
// lines has the same range.
//
// The agent reads the saved files, so the user must save the files of the
// review before a submit.
//
// If rv does not know the ID of a change, it sends the current changes again.

type position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type textRange struct {
	Start position `json:"start"`
	End   position `json:"end"`
}

// wholeLines returns the range from the line start to the line before end.
func wholeLines(start, end int) textRange {
	return textRange{position{Line: start}, position{Line: end}}
}

type statusParams struct {
	Working       bool           `json:"working"` // the review is read-only
	NotReviewable []unreviewable `json:"notReviewable"`
}

type unreviewable struct {
	URI    string `json:"uri"`
	Reason string `json:"reason"`
}

type changesParams struct {
	URI      string    `json:"uri"`
	Created  bool      `json:"created"` // the agent created the file
	Changes  []change  `json:"changes"`
	Comments []comment `json:"comments"`
}

type change struct {
	ID      int       `json:"id"`
	Range   textRange `json:"range"`
	OldText string    `json:"oldText"`
}

type comment struct {
	Range textRange `json:"range"`
	Text  string    `json:"text"`
}

type decisionParams struct {
	ID     int    `json:"id"`
	Reason string `json:"reason"` // only for a revert
}

type commentParams struct {
	URI   string    `json:"uri"`
	Range textRange `json:"range"`
	Text  string    `json:"text"` // empty: delete the comment
}

type submitResult struct {
	Woken bool `json:"woken"` // false: the agent gets the feedback with the next prompt
}

// Standard LSP messages.

type initializeParams struct {
	RootURI string `json:"rootUri"`
}

type didSaveParams struct {
	TextDocument struct {
		URI string `json:"uri"`
	} `json:"textDocument"`
}

type textEdit struct {
	Range   textRange `json:"range"`
	NewText string    `json:"newText"`
}

type deleteFile struct {
	Kind string `json:"kind"`
	URI  string `json:"uri"`
}

type workspaceEdit struct {
	Changes         map[string][]textEdit `json:"changes,omitempty"`
	DocumentChanges []deleteFile          `json:"documentChanges,omitempty"`
}
