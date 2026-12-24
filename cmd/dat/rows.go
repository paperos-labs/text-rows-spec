package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Field is one cell of a Table. Null is the ASV positive-null (NAK);
// it is only ever true for ASV input. Empty Value with Null=false is
// the type's zero value.
type Field struct {
	Value string
	Null  bool
}

// Table is the common in-memory form of ASV, CSV, and TSV input.
// Header is the nameline (or the CSV/TSV first row). Types is the
// ASV schema line ("text"/"binary") and is nil for CSV/TSV input.
type Table struct {
	Header []string
	Types  []string
	Rows   [][]Field
}

const (
	us  = 0x1F // Unit Separator: field separator
	rs  = 0x1E // Record Separator: record separator
	nak = 0x15 // Positive-null sentinel (only legal as a whole field)
	sub = 0x1A // Substitute: lossy replacement for US/RS/NAK in text
)

func parse(format string, in []byte) (*Table, error) {
	if len(in) == 0 {
		return nil, errEmpty
	}
	switch format {
	case "asv":
		return parseASV(in)
	case "csv":
		return parseCSV(in)
	case "tsv":
		return parseTSV(in)
	}
	return nil, fmt.Errorf("unknown format %q", format)
}

func detectFormat(in []byte) string {
	if bytes.ContainsAny(in, string([]byte{us, rs})) {
		return "asv"
	}
	first := in
	if i := bytes.IndexByte(in, '\n'); i >= 0 {
		first = in[:i]
	}
	if bytes.IndexByte(first, '\t') >= 0 {
		return "tsv"
	}
	return "csv"
}

// ---- ASV ----

func parseASV(in []byte) (*Table, error) {
	parts := bytes.Split(in, []byte{rs})
	if len(parts) < 2 {
		return nil, errors.New("missing schema line")
	}
	if len(parts) > 2 && len(parts[len(parts)-1]) == 0 {
		return nil, errors.New("trailing RS")
	}
	header := bytes.Split(parts[0], []byte{us})
	types := bytes.Split(parts[1], []byte{us})
	if len(header) != len(types) {
		return nil, fmt.Errorf("nameline has %d fields, schema line has %d", len(header), len(types))
	}
	tab := &Table{Header: make([]string, len(header)), Types: make([]string, len(types))}
	for i, n := range header {
		if len(n) == 0 || bytes.IndexByte(n, nak) >= 0 {
			return nil, fmt.Errorf("invalid nameline entry %q", n)
		}
		tab.Header[i] = string(n)
	}
	for i, t := range types {
		ts := string(t)
		if ts != "text" && ts != "binary" {
			return nil, fmt.Errorf("column %q: unknown type %q", tab.Header[i], ts)
		}
		tab.Types[i] = ts
	}
	for _, rec := range parts[2:] {
		fields := bytes.Split(rec, []byte{us})
		if len(fields) != len(tab.Header) {
			return nil, fmt.Errorf("record has %d fields, nameline has %d", len(fields), len(tab.Header))
		}
		row := make([]Field, len(fields))
		for i, f := range fields {
			switch {
			case len(f) == 1 && f[0] == nak:
				row[i] = Field{Null: true}
			case len(f) == 0:
				row[i] = Field{}
			default:
				if bytes.IndexByte(f, nak) >= 0 {
					return nil, errors.New("embedded NAK")
				}
				if tab.Types[i] == "binary" && !isHexLower(f) {
					return nil, fmt.Errorf("column %q: invalid hex %q", tab.Header[i], f)
				}
				row[i] = Field{Value: string(f)}
			}
		}
		tab.Rows = append(tab.Rows, row)
	}
	return tab, nil
}

func writeASV(w io.Writer, tab *Table) error {
	var b bytes.Buffer
	b.WriteString(strings.Join(tab.Header, string(rune(us))))
	b.WriteByte(rs)
	types := tab.Types
	if types == nil {
		types = make([]string, len(tab.Header))
		for i := range types {
			types[i] = "text"
		}
	}
	b.WriteString(strings.Join(types, string(rune(us))))
	for _, row := range tab.Rows {
		b.WriteByte(rs)
		for i, f := range row {
			if i > 0 {
				b.WriteByte(us)
			}
			switch {
			case f.Null:
				b.WriteByte(nak)
			case tab.Types != nil && i < len(tab.Types) && tab.Types[i] == "binary":
				b.WriteString(f.Value) // already hex on the wire
			default:
				b.Write(sanitizeText(f.Value))
			}
		}
	}
	_, err := w.Write(b.Bytes())
	return err
}

// sanitizeText replaces US, RS, and NAK with SUB: lossy, by design.
func sanitizeText(s string) []byte {
	out := make([]byte, 0, len(s))
	for _, c := range []byte(s) {
		switch c {
		case us, rs, nak:
			out = append(out, sub)
		default:
			out = append(out, c)
		}
	}
	return out
}

func isHexLower(b []byte) bool {
	if len(b)%2 != 0 {
		return false
	}
	for _, c := range b {
		if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') {
			continue
		}
		return false
	}
	return true
}

// ---- CSV (RFC 4180) ----

func parseCSV(in []byte) (*Table, error) {
	r := csv.NewReader(bytes.NewReader(in))
	recs, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(recs) == 0 {
		return nil, errEmpty
	}
	tab := &Table{Header: recs[0]}
	for _, rec := range recs[1:] {
		row := make([]Field, len(rec))
		for i, v := range rec {
			row[i] = Field{Value: v}
		}
		tab.Rows = append(tab.Rows, row)
	}
	return tab, nil
}

func writeCSV(w io.Writer, tab *Table) error {
	cw := csv.NewWriter(w)
	cw.UseCRLF = true // RFC 4180
	if err := cw.Write(tab.Header); err != nil {
		return err
	}
	for _, row := range tab.Rows {
		rec := make([]string, len(row))
		for i, f := range row {
			rec[i] = f.Value // Null has no CSV form: writes as empty
		}
		if err := cw.Write(rec); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// ---- TSV (IANA) ----

// parseTSV reads IANA TSV: the first line is the nameline, fields are
// TAB-separated, one record per line. Fields that are JSON-encoded
// strings (as writeTSV produces for TAB/NEWLINE content) are decoded.
func parseTSV(in []byte) (*Table, error) {
	lines := strings.Split(string(in), "\n")
	if n := len(lines); n > 0 && lines[n-1] == "" {
		lines = lines[:n-1] // final newline
	}
	if len(lines) == 0 {
		return nil, errEmpty
	}
	splitLine := func(line string) ([]string, error) {
		line = strings.TrimSuffix(line, "\r")
		parts := strings.Split(line, "\t")
		for i, p := range parts {
			if strings.HasPrefix(p, "\"") {
				var s string
				if err := json.Unmarshal([]byte(p), &s); err == nil {
					parts[i] = s
				}
				// Not valid JSON: keep literally (lenient).
			}
		}
		return parts, nil
	}
	header, _ := splitLine(lines[0])
	tab := &Table{Header: header}
	for _, line := range lines[1:] {
		fields, _ := splitLine(line)
		if len(fields) != len(header) {
			return nil, fmt.Errorf("record has %d fields, nameline has %d", len(fields), len(header))
		}
		row := make([]Field, len(fields))
		for i, v := range fields {
			row[i] = Field{Value: v}
		}
		tab.Rows = append(tab.Rows, row)
	}
	return tab, nil
}

func writeTSV(w io.Writer, tab *Table) error {
	var b strings.Builder
	writeRow := func(rec []string) error {
		for i, v := range rec {
			if i > 0 {
				b.WriteByte('\t')
			}
			if strings.ContainsAny(v, "\t\n\r") {
				enc, err := json.Marshal(v) // IANA: JSON for TAB/NEWLINE fields
				if err != nil {
					return err
				}
				b.Write(enc)
			} else {
				b.WriteString(v)
			}
		}
		b.WriteByte('\n')
		return nil
	}
	if err := writeRow(tab.Header); err != nil {
		return err
	}
	for _, row := range tab.Rows {
		rec := make([]string, len(row))
		for i, f := range row {
			rec[i] = f.Value // Null has no TSV form: writes as empty
		}
		if err := writeRow(rec); err != nil {
			return err
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}
