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

const answerFormat = `Read all the feedback and do the work that it asks for. Then answer in the format below. Give each comment, reverted change and edited change its own entry, in the order of the file. Use the path and the lines from the file.

1. **main.go:12** comment: "Why is this necessary?"
   The answer to the question, or what you changed.
2. **main.go:20** reverted: "The reason of the user"
   What you do because of it.
3. **main.go:31** edited
   What you do because of it, or "No other changes."

Accepted: 4 changes. Open: 1 change.

If a comment is long, quote only its start. If the user also wrote a prompt, answer the prompt after this list.`

// summary tells the agent what the user did, where the feedback is and how to
// answer it.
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
	return fmt.Sprintf("The user %s and %s. The feedback is in `%s`.\n\n%s", strings.Join(parts[:last], ", "), parts[last], path, answerFormat)
}
