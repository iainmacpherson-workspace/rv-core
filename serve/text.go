package serve

import (
	"fmt"
	"strings"

	"github.com/iainmacpherson-workspace/rv-core/review"
)

const workflow = `The user reviews your edits in their editor, with a tool called rv. Edit files as normal. When your turn ends, the user sees your changes as a review.

The review contains only the changes that you make with your edit tools, and not the changes that you make with commands.

The user accepts, reverts or edits each change, and can write comments. Their feedback is in an XML file. You get its path in a new turn or with their next prompt. The file contains:

` + review.Format + `

The user can change files during a review, so a file can differ from what you wrote.`

// summary tells the agent what the user did, and where the feedback is.
func summary(c review.Counts, path string) string {
	parts := []string{"reviewed your changes"}
	add := func(n int, verb, noun string) {
		if n == 1 {
			parts = append(parts, fmt.Sprintf("%s 1 %s", verb, noun))
		} else if n > 1 {
			parts = append(parts, fmt.Sprintf("%s %d %ss", verb, n, noun))
		}
	}
	add(c.Comments, "wrote", "comment")
	add(c.Reverted, "reverted", "change")
	add(c.Edited, "edited", "change")
	add(c.Accepted, "accepted", "change")
	last := len(parts) - 1
	return fmt.Sprintf("The user %s and %s. The feedback is in `%s`.", strings.Join(parts[:last], ", "), parts[last], path)
}
