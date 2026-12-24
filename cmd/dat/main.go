package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

// dat prints TRS files (and CSV/TSV) as aligned tables, and converts
// between TRS, CSV (RFC 4180), and TSV (IANA, JSON-encoded fields that
// contain TAB or NEWLINE).
//
// Input is a file argument or stdin. Output defaults to a table;
// -to csv|tsv|trs writes one of the wire formats instead.
func main() {
	from := flag.String("from", "auto", "input format: auto|trs|csv|tsv")
	to := flag.String("to", "table", "output: table|trs|csv|tsv")
	maxWidth := flag.Int("max-width", 40, "maximum column width for table display (0 = unlimited)")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: dat [-from trs|csv|tsv|auto] [-to table|trs|csv|tsv] [-max-width N] [file]\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	if flag.NArg() > 1 {
		fatalf("expected at most one file argument, got %d", flag.NArg())
	}
	in, err := readInput(flag.Arg(0))
	if err != nil {
		fatalf("%v", err)
	}

	format := *from
	if format == "auto" {
		format = detectFormat(in)
	}
	switch format {
	case "trs", "csv", "tsv":
	default:
		fatalf("unknown input format %q", format)
	}

	tab, err := parse(format, in)
	if err != nil {
		fatalf("%s: %v", format, err)
	}

	switch *to {
	case "table":
		if err := printTable(os.Stdout, tab, *maxWidth); err != nil {
			fatalf("%v", err)
		}
	case "trs":
		if err := writeTRS(os.Stdout, tab); err != nil {
			fatalf("%v", err)
		}
	case "csv":
		if err := writeCSV(os.Stdout, tab); err != nil {
			fatalf("%v", err)
		}
	case "tsv":
		if err := writeTSV(os.Stdout, tab); err != nil {
			fatalf("%v", err)
		}
	default:
		fatalf("unknown output %q", *to)
	}
}

func readInput(path string) ([]byte, error) {
	if path == "" {
		return io.ReadAll(os.Stdin)
	}
	return os.ReadFile(path)
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "dat: "+format+"\n", args...)
	os.Exit(1)
}

var errEmpty = errors.New("empty input")
