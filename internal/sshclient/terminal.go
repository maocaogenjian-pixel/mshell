package sshclient

import (
	"regexp"
)

var ansiSequence = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07]*(?:\x07|\x1b\\)|[@-_])`)

// PlainText converts common terminal control output into readable text for the MVP UI.
func PlainText(data []byte) string {
	data = ansiSequence.ReplaceAll(data, nil)
	runes := []rune(string(data))
	result := make([]rune, 0, len(runes))
	lineStart := 0
	for index := 0; index < len(runes); index++ {
		switch runes[index] {
		case '\x00':
			continue
		case '\r':
			if index+1 < len(runes) && runes[index+1] == '\n' {
				result = append(result, '\n')
				lineStart = len(result)
				index++
				continue
			}
			// A bare carriage return moves the cursor to column zero. Keep
			// only the replacement text that follows it on the current line.
			result = result[:lineStart]
		case '\b':
			if len(result) > lineStart {
				result = result[:len(result)-1]
			}
		case '\n':
			result = append(result, '\n')
			lineStart = len(result)
		default:
			result = append(result, runes[index])
		}
	}
	return string(result)
}
