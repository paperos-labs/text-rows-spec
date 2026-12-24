package main

import (
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// printTable renders tab as an aligned grid: equal column widths,
// cells wrapped within their column. For TRS input the schema line
// is shown as a second header row.
func printTable(w io.Writer, tab *Table, maxWidth int) error {
	ncols := len(tab.Header)
	widths := make([]int, ncols)
	measure := func(cells []string) {
		for i, c := range cells {
			if i >= ncols {
				break
			}
			if n := utf8.RuneCountInString(c); n > widths[i] {
				widths[i] = n
			}
		}
	}
	measure(tab.Header)
	if tab.Types != nil {
		measure(tab.Types)
	}
	for _, row := range tab.Rows {
		measure(rowValues(row))
	}
	for i := range widths {
		if maxWidth > 0 && widths[i] > maxWidth {
			widths[i] = maxWidth
		}
		if widths[i] < 1 {
			widths[i] = 1
		}
	}

	writeRow := func(cells []string) {
		wrapped := make([][]string, len(cells))
		height := 1
		for i, c := range cells {
			if i >= len(widths) {
				break
			}
			wrapped[i] = wrapCell(c, widths[i])
			if len(wrapped[i]) > height {
				height = len(wrapped[i])
			}
		}
		for line := 0; line < height; line++ {
			for i, col := range wrapped {
				if i > 0 {
					fmt.Fprint(w, "  ")
				}
				text := ""
				if line < len(col) {
					text = col[line]
				}
				fmt.Fprint(w, padRight(text, widths[i]))
			}
			fmt.Fprintln(w)
		}
	}
	writeRule := func() {
		for i, wd := range widths {
			if i > 0 {
				fmt.Fprint(w, "  ")
			}
			fmt.Fprint(w, strings.Repeat("-", wd))
		}
		fmt.Fprintln(w)
	}

	writeRow(tab.Header)
	writeRule()
	if tab.Types != nil {
		writeRow(tab.Types)
		writeRule()
	}
	for _, row := range tab.Rows {
		writeRow(rowValues(row))
	}
	return nil
}

func rowValues(row []Field) []string {
	out := make([]string, len(row))
	for i, f := range row {
		if f.Null {
			out[i] = "<null>"
		} else {
			out[i] = f.Value
		}
	}
	return out
}

// wrapCell word-wraps s to width runes, hard-breaking words that are
// longer than width. Empty input yields one empty line.
func wrapCell(s string, width int) []string {
	if width <= 0 || utf8.RuneCountInString(s) <= width {
		return []string{s}
	}
	var lines []string
	cur := ""
	flush := func() {
		if cur != "" {
			lines = append(lines, cur)
			cur = ""
		}
	}
	for _, word := range strings.Fields(s) {
		for utf8.RuneCountInString(word) > width {
			flush()
			head, tail := splitRunes(word, width)
			lines = append(lines, head)
			word = tail
		}
		switch {
		case cur == "":
			cur = word
		case utf8.RuneCountInString(cur)+1+utf8.RuneCountInString(word) <= width:
			cur += " " + word
		default:
			flush()
			cur = word
		}
	}
	flush()
	if len(lines) == 0 {
		return []string{""}
	}
	return lines
}

func splitRunes(s string, n int) (head, tail string) {
	runes := []rune(s)
	return string(runes[:n]), string(runes[n:])
}

func padRight(s string, width int) string {
	if n := utf8.RuneCountInString(s); n < width {
		return s + strings.Repeat(" ", width-n)
	}
	return s
}
