package terminal

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"
)

// AvoidLineStartPunctuation moves the last grapheme of a wrapped row to the
// following row when a closing punctuation mark would otherwise start it.
// Each input line is handled separately, preserving explicit newlines.
func AvoidLineStartPunctuation(text string, width int) string {
	if width < 2 {
		return ansi.Hardwrap(text, max(1, width), true)
	}
	var output []string
	for _, line := range strings.Split(text, "\n") {
		var tokens []string
		for len(line) > 0 {
			if line[0] == '\x1b' {
				if loc := transcriptStyle.FindStringIndex(line); loc != nil && loc[0] == 0 {
					tokens = append(tokens, line[:loc[1]])
					line = line[loc[1]:]
					continue
				}
			}
			cluster, rest, _, _ := uniseg.FirstGraphemeClusterInString(line, -1)
			if len(rest) == len(line) {
				break
			}
			tokens = append(tokens, cluster)
			line = rest
		}
		var row []string
		n := 0
		for _, token := range tokens {
			w := ansi.StringWidth(token)
			if w > 0 && n > 0 && n+w > width {
				if isClosingPunctuation(token) {
					i := len(row) - 1
					for i >= 0 && ansi.StringWidth(row[i]) == 0 {
						i--
					}
					if i > 0 {
						tail := append([]string(nil), row[i:]...)
						output = append(output, strings.Join(row[:i], ""))
						row = tail
						n = ansi.StringWidth(strings.Join(row, ""))
					} else {
						output = append(output, strings.Join(row, ""))
						row = nil
						n = 0
					}
				} else {
					output = append(output, strings.Join(row, ""))
					row = nil
					n = 0
				}
			}
			row = append(row, token)
			n += w
		}
		output = append(output, strings.Join(row, ""))
	}
	return strings.Join(output, "\n")
}

func isClosingPunctuation(s string) bool {
	return strings.ContainsAny(s, "，。、．！？：；）］｝〉》」』】〕〗〙〛’”％‰…,.!?;:%)]}")
}
