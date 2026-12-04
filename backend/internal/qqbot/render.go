package qqbot

import "strings"

// replyIndent is a full-width space. QQ Markdown has no reliable nested list,
// so indentation is carried by the character itself.
const replyIndent = "　"

// replySection is one block of a formatted reply: a "▍" marker and title
// followed by indented lines. An empty title renders only the lines.
type replySection struct {
	Title string
	Lines []string
}

// renderReply turns sections into QQ custom Markdown. Headings use "##" and
// section markers use "▍", which stays visually distinct from bold inline
// values at any chat width. Empty sections are skipped so callers can build
// replies conditionally without producing stray markers.
func renderReply(heading string, sections ...replySection) string {
	blocks := []string{}
	if heading != "" {
		blocks = append(blocks, "## "+heading)
	}
	for _, section := range sections {
		if len(section.Lines) == 0 {
			continue
		}
		var block strings.Builder
		if section.Title != "" {
			block.WriteString("▍" + section.Title + "\n")
		}
		for _, line := range section.Lines {
			block.WriteString(replyIndent + line + "\n")
		}
		blocks = append(blocks, strings.TrimRight(block.String(), "\n"))
	}
	return strings.Join(blocks, "\n\n")
}

// renderItem is a bold label followed by an optional detail on one line.
func renderItem(label, detail string) string {
	if detail == "" {
		return "**" + label + "**"
	}
	return "**" + label + "**" + replyIndent + detail
}
