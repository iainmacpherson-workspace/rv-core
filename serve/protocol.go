package serve

// The messages between rv and the editor. rv is a language server on stdin and
// stdout, with these messages of its own:
//
//	to the editor (notifications, each with the complete state)
//	  rv/changes  the open changes and the comments of one file
//	  rv/status   if Claude works, and the files that cannot be reviewed; sent
//	              after the changes that belong to it
//	to rv (requests)
//	  rv/accept   accept a change
//	  rv/revert   revert a change, with an optional reason
//	  rv/comment  add, change or delete the comment of a range
//	  rv/submit   give Claude the feedback
//
// Ranges are whole lines. For a revert, rv sends workspace/applyEdit, and the
// editor must then save the file. It must have no unsaved edits before that,
// because the line numbers belong to the saved file. If rv does not know a
// change ID, it sends the current changes again. The user must also save the files
// of the review before a submit, because Claude reads the saved files.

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

// statusParams is the content of rv/status.
type statusParams struct {
	Working       bool           `json:"working"` // the review is read-only
	NotReviewable []unreviewable `json:"notReviewable"`
}

type unreviewable struct {
	URI    string `json:"uri"`
	Reason string `json:"reason"`
}

// changesParams is the content of rv/changes: the review of one file.
type changesParams struct {
	URI      string    `json:"uri"`
	Created  bool      `json:"created"` // Claude created the file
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
	Woken bool `json:"woken"` // false: Claude gets the feedback with the next prompt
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
