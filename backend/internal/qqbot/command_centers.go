package qqbot

import (
	"fmt"
	"strconv"
	"strings"
)

func paginateCommand(body string) []string {
	var pages []string
	current := ""
	for _, paragraph := range strings.Split(body, "\n\n") {
		if strings.TrimSpace(paragraph) == "" {
			continue
		}
		// Operator-defined rules can be long. Split on lines first, without
		// applying the truncation used for unbounded model-generated replies.
		for len([]rune(paragraph)) > 1300 {
			runes := []rune(paragraph)
			cut := 1300
			for i := cut - 1; i >= 650; i-- {
				if runes[i] == '\n' {
					cut = i + 1
					break
				}
			}
			if current != "" {
				pages = append(pages, current)
				current = ""
			}
			pages = append(pages, string(runes[:cut]))
			paragraph = string(runes[cut:])
		}
		if current != "" && (len([]rune(current))+len([]rune(paragraph))+2 > 1300) {
			pages = append(pages, current)
			current = ""
		}
		if current != "" {
			current += "\n\n"
		}
		current += paragraph
	}
	if current != "" {
		pages = append(pages, current)
	}
	return pages
}

func commandPageKeyboard(cmd string, page, pages int) *messageKeyboard {
	row := keyboardRow{}
	for _, dest := range []int{page - 1, page + 1} {
		if dest < 1 || dest > pages {
			continue
		}
		label := "下一页"
		if dest < page {
			label = "上一页"
		}
		command := fmt.Sprintf("%s %d", cmd, dest)
		row.Buttons = append(row.Buttons, helpCommandButton(label, command, command))
	}
	return &messageKeyboard{Content: keyboardContent{Rows: []keyboardRow{row}}}
}

func commandPageNumber(arg string) (int, bool) {
	if arg == "" {
		return 1, true
	}
	page, err := strconv.Atoi(arg)
	return page, err == nil && page > 0 && strconv.Itoa(page) == arg
}
