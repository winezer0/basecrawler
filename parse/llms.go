package parse

import (
	"regexp"
	"strings"
)

var llmsLinkPattern = regexp.MustCompile(`\[[^\]]*\]\(\s*(?:<([^>\r\n]+)>|([^\s)]+))`)

// ParseLLMS extracts Markdown link destinations from an llms.txt document.
// Links inside fenced code blocks are ignored.
func ParseLLMS(body []byte) []string {
	var links []string
	seen := make(map[string]struct{})
	inFence := false
	for _, line := range strings.Split(string(body), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		for _, match := range llmsLinkPattern.FindAllStringSubmatch(line, -1) {
			destination := match[1]
			if destination == "" {
				destination = match[2]
			}
			destination = strings.TrimSpace(destination)
			if destination == "" {
				continue
			}
			if _, ok := seen[destination]; ok {
				continue
			}
			seen[destination] = struct{}{}
			links = append(links, destination)
		}
	}
	return links
}
