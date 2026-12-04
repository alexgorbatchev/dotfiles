package drift

import (
	"fmt"
	"slices"
	"strings"

	"github.com/epiclabs-io/diff3"
)

// TextEdit is an inverse patch. It retains the replaced lines and a small amount
// of surrounding context, rather than storing a copy of the entire shared file.
type TextEdit struct {
	Before []string
	After  []string
}

// TextEdits describes the changes from before to after with one context line on
// either side where available. Context makes repeated text and deletions safer
// to identify during reversal.
func TextEdits(before, after string) ([]TextEdit, error) {
	oldLines, err := splitLines(before)
	if err != nil {
		return nil, err
	}
	newLines, err := splitLines(after)
	if err != nil {
		return nil, err
	}
	hunks := diff3.DiffComm(oldLines, newLines)
	var edits []TextEdit
	for i, hunk := range hunks {
		if hunk.Common != nil {
			continue
		}
		var edit TextEdit
		if i > 0 {
			common := hunks[i-1].Common
			if len(common) > 0 {
				edit.Before = append(edit.Before, common[len(common)-1])
				edit.After = append(edit.After, common[len(common)-1])
			}
		}
		edit.Before = append(edit.Before, hunk.File1...)
		edit.After = append(edit.After, hunk.File2...)
		if i+1 < len(hunks) {
			common := hunks[i+1].Common
			if len(common) > 0 {
				edit.Before = append(edit.Before, common[0])
				edit.After = append(edit.After, common[0])
			}
		}
		edits = append(edits, edit)
	}
	return edits, nil
}

// RevertTextEdits reverses an edit only if its recorded result has one exact
// match. A missing or ambiguous match leaves the caller's input intact.
func RevertTextEdits(current string, edits []TextEdit) (string, error) {
	lines, err := splitLines(current)
	if err != nil {
		return current, err
	}
	for i := len(edits) - 1; i >= 0; i-- {
		edit := edits[i]
		match := uniqueLineMatch(lines, edit.After)
		if match < 0 {
			return current, fmt.Errorf("recorded text edit no longer has one exact match")
		}
		lines = slices.Replace(lines, match, match+len(edit.After), edit.Before...)
	}
	return strings.Join(lines, "\n"), nil
}

func uniqueLineMatch(lines, match []string) int {
	if len(match) == 0 {
		return -1
	}
	found := -1
	for i := 0; i+len(match) <= len(lines); i++ {
		if slices.Equal(lines[i:i+len(match)], match) {
			if found >= 0 {
				return -1
			}
			found = i
		}
	}
	return found
}
