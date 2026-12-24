# ASV — ASCII-Separated Values

Version: draft-6
Status: proposal
Media type: `text/rows`
File extension: `.asv`

ASV is a flat, record-oriented data format in the family of CSV (more
specifically TSV), but built from ASCII control characters that already
exist for exactly this purpose:

| Byte | Name              | Hex    | Role                          |
|------|-------------------|--------|-------------------------------|
| US   | Unit Separator    | `0x1F` | separates fields (units)      |
| RS   | Record Separator  | `0x1E` | separates records (rows)      |
| NAK  | Negative-Ack      | `0x15` | positive-null sentinel        |
| SUB  | Substitute        | `0x1A` | lossy-replacement marker      |

ASV has **no quotes and no escapes**. Structure is unambiguous because the
separator bytes cannot legally appear inside field data.

## Why NAK instead of NUL

NUL (`0x00`) is the classic "null" sentinel, but it is hostile to tooling:
C strings truncate at NUL, many editors and pipes mangle it, and it is
invisible in every text representation. NAK (`0x15`) is a printable-range
control character with the same "something went to zero" connotation, is
safe to carry through text tooling, and never collides with NUL-terminated
protocols.

## Grammar

```
stream     = nameline RS schemaline *( RS record )
nameline   = name *( US name )        ; the header: column names
schemaline = type *( US type )        ; one type per column
type       = "text" / "binary"
name       = 1*SAFEASCII              ; non-empty; no NAK
record     = field *( US field )      ; exactly len(nameline) fields
field      = null | empty | text | binary
null       = %x15                     ; NAK — the ONLY legal NAK, never in headers
empty      = <zero bytes>             ; the column type's zero value
text       = *SAFEBYTE                ; UTF-8, no structural bytes
binary     = *HEXDIG                  ; lowercase hex, even length
```

Encoding notes:

- The first two records are the **nameline** and the **schema line** (see
  below). Both are required; the empty byte sequence is invalid.
- Data records follow, separated by RS. Zero data records is legal (the
  stream is just the two header records).
- **No trailing RS** — a stream ends with the last record. (An empty final
  record would be a single-empty-field record, representable only in
  one-column files; use NAK there instead.)
- A record has exactly as many fields as the nameline declares.
  Ragged rows are rejected — the nameline fixes the column count, as in
  TSV ("the number of tabs per line must be constant").
- Text fields are UTF-8. All multibyte sequences are `>= 0x80`, so they can
  never collide with structural bytes (`< 0x20`).
- `CR`, `LF`, and `TAB` are ordinary data bytes in ASV. Newlines carry no
  meaning; RS does. This makes ASV immune to CRLF/LF translation bugs.
- NUL (`0x00`) has no defined role. It is a legal (if unwise) data byte;
  authors are advised to avoid it for C-tooling friendliness.

## Nameline and schema line

The first two records are the header.

The **nameline** (record 1) is the column-name header — exactly TSV's
nameline (IANA `text/tab-separated-values` requires one): US-separated
names, non-empty, no NAK. Names are plain text; `!` and other punctuation
are ordinary characters.

The **schema line** (record 2) carries the types: one type token per
column, in nameline order.

```
type = "text" / "binary"
```

- `text` — the column holds text (UTF-8, no structural bytes).
- `binary` — the column holds arbitrary bytes, hex-encoded (see below).

The two header records must declare the same number of fields. Types are
declared in-band, so a ASV stream is self-describing with no sidecar file.

**Nullability is an application-level property** of a column, declared
outside ASV — but the format's rule is strict: a nullable column indicates
null with NAK, and NEVER with an empty field (an empty field always means
the type's zero value, see below).

Both header records are records and obey the same serialization rules
(US/RS in a name would be corrupted data — replaced with SUB, lossy).
NAK is invalid in either header record: names and types are never null.

Example header (three columns: two text, one binary):

```
name \x1f note \x1f payload \x1e text \x1f text \x1f binary
```

## Null and zero semantics

There are two distinct states for a field:

| Serialized bytes       | Meaning                                  |
|------------------------|------------------------------------------|
| *(empty)*              | the type's **zero value** — empty string, zero int, empty binary, etc. |
| `15` (lone NAK)        | **positive null** — present, intentionally null |

An empty field is not "null-ish"; it is the zero value of the column's
type. **Nullable fields must use NAK to indicate null** — an empty field
never means null, and a NAK never means zero. A reader of a non-nullable
column that encounters NAK has a contract violation and SHOULD reject the
record.

### Zero-value serialization

Not every type's zero value is naturally empty. Strings and lists (as
empty binary) serialize their zero value to an empty field; ints do not —
`0` is `0`.

Writers:

- Types whose zero value serializes to empty (strings, empty lists) MAY
  leave the field empty.
- Types whose zero value does not (ints, and anything else with a
  non-empty canonical zero) SHOULD serialize the zero value explicitly
  (`0`, not empty).

Readers:

- **Lenient parsers MUST accept an empty field as the type's zero value**,
  whatever the column type. Empty never means null.
- Strict parsers MAY reject an empty field in a column whose zero value is
  not naturally empty.

A field whose only byte is NAK is positively null. NAK never appears
anywhere else in a legal stream:

- On **parse**, a NAK byte inside a field with other content is a corrupt
  record; readers MUST reject it.
- On **serialize**, a NAK byte inside non-null field data is invalid and is
  replaced with SUB, same as US/RS (see below). *(Extension of the US/RS
  rule for sentinel integrity; conforming writers should apply it.)*

## Binary fields

Any field that may ever reasonably contain US (`0x1F`) or RS (`0x1E`) —
i.e. arbitrary byte payloads — **MUST be typed as binary**. Binary fields
are hex-encoded:

```
binary = 1*( %x30-39 / %x61-66 )    ; lowercase [0-9a-f], even length
```

Hex encoding guarantees the serialized bytes contain no structural
characters, so binary fields need no escaping and cannot corrupt framing.
Decoding is `hex.DecodeString` (or equivalent); odd-length or non-hex
content in a binary-typed field is a corrupt record.

The format carries its own types in-band: names in the nameline,
text/binary classification in the schema line. Every reader gets the schema
from the stream itself — no sidecar, no convention.

## Serialization rules

When serializing a **text** field, any US or RS byte in the data is invalid
and MUST be replaced with SUB (`0x1A`):

```
US (0x1F) -> SUB (0x1A)
RS (0x1E) -> SUB (0x1A)
```

This is intentionally **lossy**. ASV does not escape; if a text field would
have contained a structural byte, the data was mistyped (it should have been
binary). SUB makes the corruption visible instead of silently re-framing the
record. Round-tripping is exact only for fields that are legal text or
properly typed as binary.

SUB is an ordinary data byte on parse — it does not alter framing.

## Parse rules

A conforming reader:

1. Rejects an empty stream (the header records are required).
2. Splits the stream on RS. The first record is the **nameline**, the
   second the **schema line**; the rest are data records (zero is fine).
3. Validates the header: names non-empty and NAK-free; one type token
   (`text` or `binary`) per name; equal field counts.
4. Splits each data record on US. **Rejects any record whose field count
   differs from the nameline length.**
5. For each field:
   - lone `0x15` -> null;
   - zero bytes -> empty;
   - otherwise, if the column is binary per the schema line, hex-decode
     (reject odd length / non-hex);
   - otherwise treat as UTF-8 text (readers MAY validate UTF-8).
6. Rejects any field containing NAK alongside other bytes.

## Example

Header: nameline `name`, `note`, `payload`; schema line `text`, `text`,
`binary` (`note` is nullable per the application schema).

Two records:

| name   | note | payload (raw bytes) |
|--------|------|---------------------|
| alice  | null | `00 ff 00`          |
| `bo\x1fb` (mistyped text) | empty | `de ad be ef` |

Serialized stream, byte by byte (`\x1f` US, `\x1e` RS, `\x15` NAK,
`\x1a` SUB):

```
6e 61 6d 65              "name"      -> nameline entry
1f                       US
6e 6f 74 65              "note"      -> nameline entry
1f                       US
70 61 79 6c 6f 61 64     "payload"   -> nameline entry
1e                       RS
74 65 78 74              "text"      -> schema entry: text column
1f                       US
74 65 78 74              "text"      -> schema entry: text column
1f                       US
62 69 6e 61 72 79        "binary"    -> schema entry: binary column
1e                       RS
61 6c 69 63 65           "alice"
1f                       US
15                       NAK        -> positive null
1f                       US
30 30 66 66 30 30        "00ff00"   -> binary: hex of 00 ff 00
1e                       RS
62 6f 1a 62              "bo\x1ab"  -> US in text replaced with SUB (lossy)
1f                       US
                         (zero bytes) -> empty string
1f                       US
64 65 61 64 62 65 65 66  "deadbeef" -> binary: hex of de ad be ef
```

Note the binary column: raw bytes `00 ff 00` contain NUL, and a mistyped
text value contained US. Hex encoding keeps both out of the structural
namespace entirely — which is why anything that may contain US or RS must
be typed binary.

## Comparison with CSV

| Property          | CSV                          | ASV                              |
|-------------------|------------------------------|----------------------------------|
| Field separator   | `,`                          | US `0x1F`                        |
| Record separator  | CRLF/LF (dialect-dependent)  | RS `0x1E`, line-ending-proof     |
| Header / schema   | optional, untyped nameline   | required nameline + typed schema line |
| Column count      | varies per row (dialects)    | fixed by nameline, ragged rejected |
| Quoting/escaping  | quotes, doubled quotes, dialects | none — structurally impossible to need |
| Null vs empty     | usually conflated            | empty = zero value; NAK = null   |
| Embedded separator| quote/escape it              | mistyped: use binary (hex) field |
| Corruption signal | silent mis-parse             | SUB marker + parse rejection     |
| Dialects          | many (delimiter, quote, escape, header) | one, fixed, zero configuration |

## Reference implementations

### JavaScript — naive parser

The whole format is three operations: split rows on RS, split fields on
US, compare each field to NAK.

```js
const US = "\x1f", RS = "\x1e", NAK = "\x15";

function parseASV(text) {
  if (text === "") throw new Error("empty stream: nameline required");
  const records = text.split(RS);
  const names = records.shift().split(US); // nameline: column names
  const types = records.shift().split(US); // schema line: text | binary
  const rows = records.map((rec) =>
    rec.split(US).map((f) => (f === NAK ? null : f)));
  return { names, types, rows };
}
```

Naive means unvalidated: no field-count check, no embedded-NAK rejection,
no hex validation. Fine for well-formed streams; a conforming reader MUST
enforce the parse rules.

### Go — proper reader (mirrors encoding/csv)

The interface mirrors `encoding/csv`: `NewReader(io.Reader) *Reader`,
`Read() ([]string, error)`, `ReadAll()`, records are `[]string`,
`io.EOF` ends the stream. The one deliberate difference: a positive-null
field is returned as the `Null` constant, never as `""` (empty means the
type's zero value).

```go
// Package asv is a reference implementation of the ASV (ASCII-Separated
// Values) specification: a flat, record-oriented format framed with US (0x1F)
// and RS (0x1E), with NAK (0x15) as the positive-null sentinel.
package asv

import (
	"bytes"
	"errors"
	"fmt"
	"io"
)

// Null is the value Read returns for a positive-null (NAK) field.
// A lone NAK byte is the only legal NAK in a stream, so this string
// can never collide with legitimate field data.
const Null = "\x15"

const (
	us  = 0x1F // Unit Separator: field separator
	rs  = 0x1E // Record Separator: record separator
	nak = 0x15 // Positive-null sentinel (only legal as a whole field)
)

// Errors returned by Read and ReadAll.
var (
	ErrEmptyStream  = errors.New("asv: empty stream: nameline required")
	ErrNoSchemaLine = errors.New("asv: missing schema line")
	ErrTrailingRS   = errors.New("asv: trailing RS")
	ErrSchema       = errors.New("asv: invalid header")
	ErrFieldCount   = errors.New("asv: record field count != nameline")
	ErrEmbeddedNAK  = errors.New("asv: embedded NAK")
	ErrBadHex       = errors.New("asv: invalid hex in binary field")
)

// Column is one entry of the header: a nameline name paired with its
// schema-line type ("text" or "binary").
type Column struct {
	Name string
	Type string
}

// Reader reads ASV records. It mirrors the interface of
// encoding/csv.Reader.
type Reader struct {
	stream  []byte
	err     error
	schema  []Column
	records [][]byte // raw data records, after the schema line
	pos     int
	init    bool
}

// NewReader returns a Reader for r. Like csv.NewReader it returns no
// error: stream-level problems surface from the first Read.
func NewReader(r io.Reader) *Reader {
	stream, err := io.ReadAll(r)
	return &Reader{stream: stream, err: err}
}

// Schema returns the column definitions. It is valid after the first
// successful Read: the header records are parsed lazily.
func (rd *Reader) Schema() []Column { return rd.schema }

// Read returns the next data record, or io.EOF at the end of the
// stream. A positive-null field is returned as Null; an empty field
// (the type's zero value) is returned as "".
func (rd *Reader) Read() ([]string, error) {
	if rd.err != nil {
		return nil, rd.err
	}
	if !rd.init {
		if err := rd.parseHeader(); err != nil {
			rd.err = err
			return nil, err
		}
		rd.init = true
	}
	if rd.pos >= len(rd.records) {
		return nil, io.EOF
	}
	rec := rd.records[rd.pos]
	rd.pos++
	return rd.decode(rec)
}

// ReadAll returns all remaining records, like csv.Reader.ReadAll.
func (rd *Reader) ReadAll() ([][]string, error) {
	var rows [][]string
	for {
		rec, err := rd.Read()
		if errors.Is(err, io.EOF) {
			return rows, nil
		}
		if err != nil {
			return rows, err
		}
		rows = append(rows, rec)
	}
}

// parseHeader consumes the nameline (column names) and the schema line
// (one type token per column).
func (rd *Reader) parseHeader() error {
	if len(rd.stream) == 0 {
		return ErrEmptyStream
	}
	parts := bytes.Split(rd.stream, []byte{rs})
	if len(parts) < 2 {
		return ErrNoSchemaLine
	}
	if len(parts) > 2 && len(parts[len(parts)-1]) == 0 {
		return ErrTrailingRS
	}
	names := bytes.Split(parts[0], []byte{us})
	types := bytes.Split(parts[1], []byte{us})
	if len(names) != len(types) {
		return fmt.Errorf("%w: %d names, %d types", ErrSchema, len(names), len(types))
	}
	for i, n := range names {
		if len(n) == 0 || bytes.IndexByte(n, nak) >= 0 {
			return fmt.Errorf("%w: bad name %q", ErrSchema, n)
		}
		t := string(types[i])
		if t != "text" && t != "binary" {
			return fmt.Errorf("%w: column %q: unknown type %q", ErrSchema, n, t)
		}
		rd.schema = append(rd.schema, Column{Name: string(n), Type: t})
	}
	rd.records = parts[2:]
	return nil
}

// decode splits one raw record into fields and validates it.
func (rd *Reader) decode(rec []byte) ([]string, error) {
	fields := bytes.Split(rec, []byte{us})
	if len(fields) != len(rd.schema) {
		return nil, ErrFieldCount
	}
	out := make([]string, len(fields))
	for i, f := range fields {
		switch {
		case len(f) == 1 && f[0] == nak:
			out[i] = Null // positive null
		case len(f) == 0:
			out[i] = "" // zero value
		default:
			if bytes.IndexByte(f, nak) >= 0 {
				return nil, ErrEmbeddedNAK
			}
			if rd.schema[i].Type == "binary" && !isHex(f) {
				return nil, fmt.Errorf("%w: column %q", ErrBadHex, rd.schema[i].Name)
			}
			out[i] = string(f)
		}
	}
	return out, nil
}

// isHex reports whether b is lowercase hex of even length.
func isHex(b []byte) bool {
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
```

Usage — the worked example from above:

```go
rd := asv.NewReader(strings.NewReader(stream))
for {
	rec, err := rd.Read()
	if errors.Is(err, io.EOF) {
		break
	}
	if err != nil {
		return err
	}
	// rec[0] == "alice", rec[1] == asv.Null, rec[2] == "00ff00"
	// rec[1] == asv.Null  -> positive null (NAK)
	// rec[1] == ""        -> zero value (empty field)
}
```

### Go — writer sketch

```go
// Serialize: text fields are sanitized lossily; binary fields are hex.
func fieldBytes(v any, binary bool) []byte {
	if v == nil {
		return []byte{0x15} // NAK
	}
	switch x := v.(type) {
	case []byte:
		if binary {
			return []byte(hex.EncodeToString(x))
		}
		return sanitize(x)
	default:
		return sanitize([]byte(fmt.Sprint(x)))
	}
}

func sanitize(b []byte) []byte {
	out := make([]byte, 0, len(b))
	for _, c := range b {
		switch c {
		case 0x1F, 0x1E, 0x15: // US, RS, NAK -> SUB (lossy, by design)
			out = append(out, 0x1A)
		default:
			out = append(out, c)
		}
	}
	return out
}
```

## Tools

`cmd/dat` is a bat-like viewer and converter for ASV (and CSV/TSV):

```sh
go run ./cmd/dat/ file.asv            # aligned table (stdin if no file)
dat -from csv -to tsv < data.csv      # convert; flags precede the file
dat -from auto -max-width 30 file.asv # wrap cells at 30 runes (default 40)
```

- **Table**: equal column widths from the widest cell; cells wrap
  (word boundaries, hard-breaking long words) within their column.
  Nulls display as `<null>`; for ASV input the schema line is shown as a
  second header row. `-max-width 0` disables wrapping.
- **ASV → CSV** (RFC 4180, CRLF): nulls have no CSV form and write as
  empty fields (indistinguishable from zero values); binary columns keep
  their hex representation.
- **ASV/CSV → TSV** (IANA): fields containing TAB or NEWLINE are
  JSON-encoded (`"has\ttab"`); nulls write as empty, like CSV.
- **CSV/TSV → ASV**: all columns become `text` (neither format carries
  types); US/RS/NAK in a field are SUB-sanitized per the serialization
  rules. TSV fields that are valid JSON strings are decoded; invalid
  JSON is kept literally.
- `-from auto` (default) detects ASV by the presence of US/RS, TSV by a
  TAB in the first line, otherwise CSV.

## Open questions

- Type vocabulary: the schema line defines only `text` and `binary`.
  Application types (int, bool, list, …) choose one of these as their wire
  type; the format itself knows only the two. Revisit a richer vocabulary
  only if interop demands it.
- Uppercase hex for binary fields: draft-6 mandates lowercase. Revisit only
  if interop demands it.

## References

- IANA media type registration, `text/tab-separated-values`:
  <https://www.iana.org/assignments/media-types/text/tab-separated-values>
  — the registration carries its own embedded specification, "Definition of
  tab-separated-values (tsv)": the nameline requirement, the
  constant-field-count rule ("the number of tabs per line must be
  constant"), and the BNF `tsv ::= nameline record+`. ASV's nameline
  follows it directly; the typed schema line is ASV's addition.
- RFC 4180, "Common Format and MIME Type for Comma-Separated Values
  (CSV)", <https://www.rfc-editor.org/rfc/rfc4180> — the CSV grammar the
  comparison table refers to.
- ISO/IEC 6429 (ECMA-43), "Control Functions for Coded Character Sets" —
  the C0 control set that defines US (0x1F), RS (0x1E), NAK (0x15), and
  SUB (0x1A).
