package main

import (
	"bytes"
	"strings"
	"testing"
)

const asvExample = "name\x1fnote\x1fpayload\x1e" +
	"text\x1ftext\x1fbinary\x1e" +
	"alice\x1f\x15\x1f00ff00\x1e" +
	"bo\x1ab\x1f\x1fdeadbeef"

func mustParse(t *testing.T, format, in string) *Table {
	t.Helper()
	tab, err := parse(format, []byte(in))
	if err != nil {
		t.Fatalf("parse %s: %v", format, err)
	}
	return tab
}

func TestParseASVExample(t *testing.T) {
	tab := mustParse(t, "asv", asvExample)
	if len(tab.Header) != 3 || tab.Header[2] != "payload" {
		t.Fatalf("header: %v", tab.Header)
	}
	if tab.Types[2] != "binary" {
		t.Fatalf("types: %v", tab.Types)
	}
	if len(tab.Rows) != 2 {
		t.Fatalf("rows: %d", len(tab.Rows))
	}
	if !tab.Rows[0][1].Null {
		t.Errorf("row 0 field 1 should be null, got %+v", tab.Rows[0][1])
	}
	if tab.Rows[1][1].Value != "" || tab.Rows[1][1].Null {
		t.Errorf("row 1 field 1 should be zero value, got %+v", tab.Rows[1][1])
	}
}

func TestASVRoundTrip(t *testing.T) {
	tab := mustParse(t, "asv", asvExample)
	var b bytes.Buffer
	if err := writeASV(&b, tab); err != nil {
		t.Fatal(err)
	}
	if b.String() != asvExample {
		t.Errorf("round trip mismatch:\n got %q\nwant %q", b.String(), asvExample)
	}
}

func TestPrintTable(t *testing.T) {
	tab := mustParse(t, "asv", asvExample)
	var b bytes.Buffer
	if err := printTable(&b, tab, 0); err != nil {
		t.Fatal(err)
	}
	want := "name   note    payload \n" +
		"-----  ------  --------\n" +
		"text   text    binary  \n" +
		"-----  ------  --------\n" +
		"alice  <null>  00ff00  \n" +
		"bo\x1ab           deadbeef\n"
	if b.String() != want {
		t.Errorf("got:\n%q\nwant:\n%q", b.String(), want)
	}
}

func TestPrintTableWrap(t *testing.T) {
	tab := mustParse(t, "csv", "name,note\nlong word here,short\n")
	var b bytes.Buffer
	if err := printTable(&b, tab, 5); err != nil {
		t.Fatal(err)
	}
	want := "name   note \n" +
		"-----  -----\n" +
		"long   short\n" +
		"word        \n" +
		"here        \n"
	if b.String() != want {
		t.Errorf("got:\n%q\nwant:\n%q", b.String(), want)
	}
}

func TestCSVRoundTrip(t *testing.T) {
	const in = "name,note\r\n\"alice, the great\",\"line1\r\nline2\"\r\n"
	tab := mustParse(t, "csv", in)
	var b bytes.Buffer
	if err := writeCSV(&b, tab); err != nil {
		t.Fatal(err)
	}
	if b.String() != in {
		t.Errorf("round trip mismatch:\n got %q\nwant %q", b.String(), in)
	}
}

func TestASVtoCSVNullBecomesEmpty(t *testing.T) {
	tab := mustParse(t, "asv", asvExample)
	var b bytes.Buffer
	if err := writeCSV(&b, tab); err != nil {
		t.Fatal(err)
	}
	want := "name,note,payload\r\nalice,,00ff00\r\nbo\x1ab,,deadbeef\r\n"
	if b.String() != want {
		t.Errorf("got %q, want %q", b.String(), want)
	}
}

func TestTSVJSONEncoding(t *testing.T) {
	tab := mustParse(t, "csv", "name,note\na,\"has\ttab\"\nb,\"has\nnewline\"\n")
	var b bytes.Buffer
	if err := writeTSV(&b, tab); err != nil {
		t.Fatal(err)
	}
	want := "name\tnote\n" +
		"a\t\"has\\ttab\"\n" +
		"b\t\"has\\nnewline\"\n"
	if b.String() != want {
		t.Errorf("got %q, want %q", b.String(), want)
	}
	// And back: TSV parse decodes the JSON fields.
	tab2 := mustParse(t, "tsv", want)
	if tab2.Rows[0][1].Value != "has\ttab" || tab2.Rows[1][1].Value != "has\nnewline" {
		t.Errorf("TSV decode: %+v", tab2.Rows)
	}
}

func TestCSVtoASVAllText(t *testing.T) {
	tab := mustParse(t, "csv", "a,b\r\n1,2\r\n")
	var b bytes.Buffer
	if err := writeASV(&b, tab); err != nil {
		t.Fatal(err)
	}
	want := "a\x1fb\x1etext\x1ftext\x1e1\x1f2"
	if b.String() != want {
		t.Errorf("got %q, want %q", b.String(), want)
	}
}

func TestDetectFormat(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"a\x1fb\x1etext\x1ftext\x1e1", "asv"},
		{"a\tb\n1\t2\n", "tsv"},
		{"a,b\n1,2\n", "csv"},
		{"onlycol\n1\n", "csv"},
	}
	for _, tt := range tests {
		if got := detectFormat([]byte(tt.in)); got != tt.want {
			t.Errorf("detectFormat(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		format string
		in     string
	}{
		{"asv", ""},
		{"asv", "a"},
		{"asv", "a\x1etext\x1e"},
		{"asv", "a\x1fb\x1etext\x1e1"},
		{"asv", "a\x1eweird\x1e1"},
		{"asv", "a!\x1ebinary\x1eAB"},
		{"asv", "a\x1etext\x1e\x15\x15"},
		{"csv", ""},
		{"tsv", "a\tb\n1\n"},
	}
	for _, tt := range tests {
		if _, err := parse(tt.format, []byte(tt.in)); err == nil {
			t.Errorf("parse %s %q: expected error, got nil", tt.format, tt.in)
		}
	}
}

func TestWrapCell(t *testing.T) {
	tests := []struct {
		in    string
		width int
		want  []string
	}{
		{"short", 10, []string{"short"}},
		{"", 10, []string{""}},
		{"one two three", 7, []string{"one two", "three"}},
		{"abcdefghij", 4, []string{"abcd", "efgh", "ij"}},
	}
	for _, tt := range tests {
		got := wrapCell(tt.in, tt.width)
		if strings.Join(got, "|") != strings.Join(tt.want, "|") {
			t.Errorf("wrapCell(%q, %d) = %v, want %v", tt.in, tt.width, got, tt.want)
		}
	}
}
