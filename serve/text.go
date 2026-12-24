package serve

import (
	"fmt"
	"strings"

	"rv/review"
)

// workflow explains the review to Claude at the start of a session.
const workflow = `The user reviews your edits in their editor, with a tool called rv. You edit files as normal. When your turn ends, the user sees your changes as a review.

Only changes made with the Edit and Write tools appear in the review.

The user accepts, comments on, reverts or edits each change. Their feedback is in an XML file. You get its path in a new turn or with their next prompt. The file contains:

- comment: the user asks a question or wants a change.
- reverted: the user removed this change and does not want it back.
- edited: the user changed your code. Their version is the correct one.
- accepted: this change is finished.
- open: the user has not decided yet.

The user can change files during a review, so a file can differ from what you wrote.`

// summary tells Claude what the user did, and where the feedback is.
func summary(c review.Counts, path string) string {
	parts := []string{"reviewed your changes"}
	add := func(n int, verb, noun string) {
		if n == 1 {
			parts = append(parts, fmt.Sprintf("%s 1 %s", verb, noun))
		} else if n > 1 {
			parts = append(parts, fmt.Sprintf("%s %d %ss", verb, n, noun))
		}
	}
	add(c.Comments, "left", "comment")
	add(c.Reverted, "reverted", "change")
	add(c.Edited, "edited", "change")
	add(c.Accepted, "accepted", "change")
	last := len(parts) - 1
	return fmt.Sprintf("The user has %s and %s. The feedback is in `%s`.", strings.Join(parts[:last], ", "), parts[last], path)
}
