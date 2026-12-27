package app

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"

	"github.com/baalimago/slivingdoc/internal/notebook"
	"github.com/baalimago/slivingdoc/internal/tui"
)

// jsonSchemaVersion is the version of the JSON result records. Field names,
// types, and this value are stable within one version (worklog: Router-wide
// JSON query output, J2).
const jsonSchemaVersion = 1

// StatusResult is the status query result: every machine-readable fact of a
// notebook's local view, with an explicit field for each and an always
// non-nil Changes array (J2, J6).
type StatusResult struct {
	Type          string       `json:"type"`
	SchemaVersion int          `json:"schema_version"`
	Path          string       `json:"path"`
	Target        string       `json:"target"`
	Generation    uint64       `json:"generation"`
	Pulled        bool         `json:"pulled"`
	Recovery      bool         `json:"recovery_required"`
	Changes       []ChangeItem `json:"changes"`
}

// LogResult is the log query result: the publications this machine holds,
// newest first, and whether older ones exist (J2).
type LogResult struct {
	Type          string    `json:"type"`
	SchemaVersion int       `json:"schema_version"`
	Path          string    `json:"path"`
	Entries       []LogItem `json:"entries"`
	HasMore       bool      `json:"has_more"`
}

// ChangeItem is one file that differs from the accepted state.
type ChangeItem struct {
	Path       string `json:"path"`
	Kind       string `json:"kind"`
	Insertions int    `json:"insertions"`
	Deletions  int    `json:"deletions"`
}

// LogItem is one accepted publication.
type LogItem struct {
	Author       string    `json:"author"`
	Created      time.Time `json:"created"`
	Message      string    `json:"message"`
	FilesChanged *int      `json:"files_changed"`
	Insertions   *int      `json:"insertions"`
	Deletions    *int      `json:"deletions"`
}

// JSONOutput reports whether the router selected JSONL output. app cannot
// import cli, so the router hands the mode over as a plain int on
// ProcessOptions; every presenter reads it through this one helper.
func JSONOutput(opts ProcessOptions) bool { return opts.Output != 0 }

// WriteJSONLine writes record as one compact JSON object followed by one
// newline, the JSONL shape every query result and router record has. It
// returns the encoding or write failure it hit, so a caller never claims
// success after a partial record (J1).
func WriteJSONLine(out io.Writer, record any) error {
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	for len(data) > 0 {
		n, err := out.Write(data)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	return nil
}

// ReportStatusJSON writes the status query result, or the error of writing
// it. The typed record carries the same facts the text report shows, with an
// empty Changes array when the directory has none and in recovery mode. A
// domain refusal never reaches this presenter: the command returns it to the
// router, which writes the normalized error record instead (J2, J6).
func ReportStatusJSON(out io.Writer, st notebook.Status, path, target string) error {
	changes := make([]ChangeItem, 0, len(st.Changes))
	for _, c := range st.Changes {
		changes = append(changes, ChangeItem{Path: c.Path, Kind: string(c.Kind), Insertions: c.Insertions, Deletions: c.Deletions})
	}
	return WriteJSONLine(out, StatusResult{
		Type:          "status",
		SchemaVersion: jsonSchemaVersion,
		Path:          path,
		Target:        target,
		Generation:    st.Generation,
		Pulled:        st.Pulled,
		Recovery:      st.RecoveryRequired,
		Changes:       changes,
	})
}

// ReportLogJSON writes the log query result, or the error of writing it. The
// entries keep the newest-first order of the history and carry the complete
// message, with control characters a publication may hold painted out so no
// raw escape reaches the caller; the truncation fact becomes has_more (J2).
func ReportLogJSON(out io.Writer, h notebook.History, path string) error {
	entries := make([]LogItem, 0, len(h.Entries))
	for _, e := range h.Entries {
		item := LogItem{Author: e.Author, Created: e.Created, Message: plainLogMessage(e.Message)}
		if e.Changed != nil {
			item.FilesChanged = new(e.Changed.Files)
			item.Insertions = new(e.Changed.Insertions)
			item.Deletions = new(e.Changed.Deletions)
		}
		entries = append(entries, item)
	}
	return WriteJSONLine(out, LogResult{
		Type:          "log",
		SchemaVersion: jsonSchemaVersion,
		Path:          path,
		Entries:       entries,
		HasMore:       h.More,
	})
}

// plainLogMessage drops the control characters a publication message may
// carry while keeping its lines: the JSON record is read by machines that
// must never receive a raw terminal escape.
func plainLogMessage(message string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) {
			return ' '
		}
		return r
	}, message)
}

// ReportStatus prints the status of the notebook at path and returns nil, or
// renders a domain error like Report does. source is the setting that named
// the target, as Runtime.SpaceSource words it; only a remembered target adds a
// trailer, because a source the operator set by hand needs no explanation
// (architecture/config.md, The operator surface of the record).
func ReportStatus(out io.Writer, st notebook.Status, err error, path, target, source string, env []string, readOnly, writable []string) error {
	p := tui.Detect(out, EnvLookup(env))
	if err != nil {
		return reportError(out, err, p, readOnly, writable)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s%s  %s\n", p.Mark(tui.Done), p.Brand(path), p.Dim(target))
	switch source {
	case rememberedSource:
		b.WriteString(p.Dim("space: "+source) + "\n")
	case rememberedBucketSource:
		b.WriteString(p.Dim("bucket: "+source) + "\n")
	}
	switch {
	case st.Generation == 0 && !st.Pulled:
		b.WriteString("not pulled yet: run 'slivingdoc pull' first\n")
	default:
		fmt.Fprintf(&b, "generation %d\n", st.Generation)
	}
	if st.RecoveryRequired {
		b.WriteString(p.Warn("recovery required: the next pull or commit rewrites the directory to the accepted state") + "\n")
		writePathSets(&b, writable, readOnly, p)
		io.WriteString(out, b.String())
		return nil
	}
	if len(st.Changes) == 0 {
		b.WriteString(p.Dim("no local changes") + "\n")
	}
	width := 0
	for _, c := range st.Changes {
		width = max(width, len(c.Kind))
	}
	for _, c := range st.Changes {
		counts := make([]string, 0, 2)
		if c.Insertions > 0 {
			counts = append(counts, p.Good(fmt.Sprintf("+%d", c.Insertions)))
		}
		if c.Deletions > 0 {
			counts = append(counts, p.Bad(fmt.Sprintf("-%d", c.Deletions)))
		}
		fmt.Fprintf(&b, "  %-*s  %s  %s\n", width, c.Kind, c.Path, strings.Join(counts, " "))
	}
	writePathSets(&b, writable, readOnly, p)
	io.WriteString(out, b.String())
	return nil
}

// ReportLog prints the recent publications, newest first, in a column table
// whose metadata columns adapt to the stream's width.
func ReportLog(out io.Writer, h notebook.History, err error, path string, env []string) error {
	p := tui.Detect(out, EnvLookup(env))
	if err != nil {
		return reportError(out, err, p, nil, nil)
	}
	var b strings.Builder
	if len(h.Entries) == 0 {
		fmt.Fprintf(&b, "%s%s\n", p.Mark(tui.Done), p.Dim("no publications yet at "+path+": run 'slivingdoc pull' first"))
		io.WriteString(out, b.String())
		return nil
	}
	fmt.Fprintf(&b, "%s%s\n", p.Mark(tui.Done), p.Brand(path))
	layout := newLogLayout(h.Entries, tui.Width(out))
	b.WriteString(layout.header(p))
	for _, e := range h.Entries {
		b.WriteString(layout.row(p, e))
	}
	if h.More {
		b.WriteString(p.Dim("older publications exist: raise --limit to see more") + "\n")
	}
	io.WriteString(out, b.String())
	return nil
}
