package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"strings"
	"testing"

	"github.com/baalimago/slivingdoc/internal/sitelogin/sitetest"
)

// unreadStdin is a stdin that fails the test if a command reads it, standing
// in for input that would block a picker or a prompt (J4).
type unreadStdin struct{ t *testing.T }

func (u unreadStdin) Read([]byte) (int, error) {
	u.t.Error("the space command read stdin")
	return 0, io.EOF
}

// jsonSpaceList runs the rig's space command in JSON mode and decodes the one
// result record it wrote. The decoder refuses a field the schema does not
// declare, so an internal type or an extra fact fails here (J2, J6).
func (r *loginRig) jsonSpaceList(t *testing.T, args ...string) (SpaceListResult, string) {
	t.Helper()
	r.output = 1
	if err := r.space(t, args...); err != nil {
		t.Fatalf("space %v = %v", args, err)
	}
	line := strings.TrimSuffix(r.out.String(), "\n")
	if strings.Contains(line, "\n") || line == "" {
		t.Fatalf("stdout = %q, want exactly one JSONL record", r.out.String())
	}
	decoder := json.NewDecoder(strings.NewReader(line))
	decoder.DisallowUnknownFields()
	var result SpaceListResult
	if err := decoder.Decode(&result); err != nil {
		t.Fatalf("stdout %q is not one space.list record: %v", line, err)
	}
	return result, line
}

// rowNames is the names of one record's rows, in the order they are emitted.
func rowNames(rows []SpaceRow) []string {
	names := make([]string, 0, len(rows))
	for _, row := range rows {
		names = append(names, row.Name)
	}
	return names
}

// TestSpacePagination proves SpaceList.2 and J5: one-based pages over the one
// global order, with total, page size and has_next facts, no row on two pages,
// and every backend group present on every page.
func TestSpacePagination(t *testing.T) {
	r := newLoginRig(t)
	r.loginOnce(t, loginToken, []sitetest.Space{
		space("notes", "ada@example.test", "write"),
		space("team", "", "read"),
		space("alpha", "ada@example.test", "write"),
	}, "--space", "notes")
	r.addS3("dev", "eu-north-1", "data", "archive")
	op := r.preparedSpace(t, "--profile", "dev")
	ctx := context.Background()

	first, err := op.SpaceList(ctx, 1, 2)
	if err != nil {
		t.Fatalf("SpaceList(1, 2) = %v", err)
	}
	if first.Type != "space.list" || first.SchemaVersion != jsonSchemaVersion || first.Page != 1 || first.PageSize != 2 || first.Total != 5 || !first.HasNext {
		t.Fatalf("first page = %+v, want page 1 of 2 over 5 targets with a next page", first)
	}
	if len(first.Groups) != 2 {
		t.Fatalf("groups = %d, want the hosted and the S3 group", len(first.Groups))
	}
	if got := rowNames(first.Groups[0].Rows); strings.Join(got, ",") != "alpha,notes" {
		t.Fatalf("page 1 hosted rows = %v, want the first two names in order", got)
	}
	if first.Groups[0].Kind != "hosted" || first.Groups[0].Default != "notes" {
		t.Fatalf("hosted group = %+v, want its kind and default", first.Groups[0])
	}
	if first.Groups[1].Kind != "s3" || first.Groups[1].Rows == nil || len(first.Groups[1].Rows) != 0 {
		t.Fatalf("s3 group = %+v, want the group kept with an empty rows array", first.Groups[1])
	}

	second, err := op.SpaceList(ctx, 2, 2)
	if err != nil {
		t.Fatalf("SpaceList(2, 2) = %v", err)
	}
	if got := rowNames(second.Groups[0].Rows); strings.Join(got, ",") != "team" {
		t.Fatalf("page 2 hosted rows = %v, want the third target", got)
	}
	if got := rowNames(second.Groups[1].Rows); strings.Join(got, ",") != "archive" {
		t.Fatalf("page 2 s3 rows = %v, want the fourth target", got)
	}
	if !second.HasNext || second.Total != 5 {
		t.Fatalf("page 2 = %+v, want another page after it", second)
	}

	third, err := op.SpaceList(ctx, 3, 2)
	if err != nil {
		t.Fatalf("SpaceList(3, 2) = %v", err)
	}
	if len(third.Groups) != 2 || len(third.Groups[0].Rows) != 0 || strings.Join(rowNames(third.Groups[1].Rows), ",") != "data" {
		t.Fatalf("page 3 = %+v, want the last target and no others", third)
	}
	if third.HasNext {
		t.Fatal("page 3 claims a next page")
	}

	beyond, err := op.SpaceList(ctx, 9, 2)
	if err != nil {
		t.Fatalf("SpaceList(9, 2) = %v, want an empty page and success", err)
	}
	if beyond.Total != 5 || beyond.HasNext || len(beyond.Groups) != 2 {
		t.Fatalf("page past the end = %+v, want the same metadata and every group", beyond)
	}
	for _, group := range beyond.Groups {
		if group.Rows == nil || len(group.Rows) != 0 {
			t.Fatalf("group %+v has rows past the end", group)
		}
	}

	again, err := op.SpaceList(ctx, 1, 2)
	if err != nil {
		t.Fatalf("SpaceList(1, 2) again = %v", err)
	}
	if !sameSpaceJSON(t, first, again) {
		t.Fatalf("two runs of the same page differ: %+v and %+v", first, again)
	}
}

func sameSpaceJSON(t *testing.T, a, b SpaceListResult) bool {
	t.Helper()
	first, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	second, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	return string(first) == string(second)
}

// TestSpacePaginationValidation proves SpaceList.1 and J5: a page or page size
// below one is refused while the flags are parsed and by SpaceList itself,
// before any backend is contacted, and a page past the end is an empty
// successful page.
func TestSpacePaginationValidation(t *testing.T) {
	r := newLoginRig(t)
	r.loginOnce(t, loginToken, []sitetest.Space{notesSpace})
	doer := newCountingDoer()
	r.doer = doer

	parse := func(args ...string) error {
		f := NewSpaceFlags()
		fs := flag.NewFlagSet("space", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		f.Bind(fs)
		return fs.Parse(args)
	}
	zero := parse("--page", "0")
	if zero == nil || !strings.Contains(zero.Error(), "at least 1") {
		t.Fatalf("--page 0 = %v, want a refusal that names the bound", zero)
	}
	if negative := parse("--page", "-1"); negative == nil {
		t.Fatal("--page -1 was accepted")
	}
	zeroSize := parse("--page-size", "0")
	if zeroSize == nil || !strings.Contains(zeroSize.Error(), "at least 1") {
		t.Fatalf("--page-size 0 = %v, want a refusal that names the bound", zeroSize)
	}
	if got := doer.count("GET /cli/v1/spaces"); got != 0 {
		t.Fatalf("a refused page listed the spaces %d times, want no backend work", got)
	}

	op := r.preparedSpace(t)
	if _, err := op.SpaceList(context.Background(), 0, 50); err == nil || !strings.Contains(err.Error(), "page must be at least 1") {
		t.Fatalf("SpaceList(0, 50) = %v, want the page refusal", err)
	}
	if _, err := op.SpaceList(context.Background(), 1, 0); err == nil || !strings.Contains(err.Error(), "page-size must be at least 1") {
		t.Fatalf("SpaceList(1, 0) = %v, want the page-size refusal", err)
	}
	if got := doer.count("GET /cli/v1/spaces"); got != 0 {
		t.Fatalf("an invalid page listed the spaces %d times, want no backend work", got)
	}

	page, err := op.SpaceList(context.Background(), 99, 50)
	if err != nil {
		t.Fatalf("SpaceList(99, 50) = %v, want an empty page and success", err)
	}
	if page.Total != 1 || page.HasNext || len(page.Groups) != 1 || len(page.Groups[0].Rows) != 0 {
		t.Fatalf("oversized page = %+v, want no rows and the total", page)
	}
	if got := doer.count("GET /cli/v1/spaces"); got != 1 {
		t.Fatalf("spaces requests = %d, want the one listing the oversized page needed", got)
	}
}

// TestSpaceJSONSchema proves SpaceList.3 and J2/J6: the record is one
// versioned space.list object whose groups name their identity, default,
// hints and rows, whose unreachable rows carry no listing facts, whose
// directories are capped, and which never marshals an internal type or a
// secret.
func TestSpaceJSONSchema(t *testing.T) {
	r := newLoginRig(t)
	r.loginOnce(t, loginToken, []sitetest.Space{notesSpace, teamSpace}, "--space", "notes")
	r.plantSettings(
		t,
		hostedRecord("/d1", "notes", ""),
		hostedRecord("/d2", "notes", ""),
		hostedRecord("/d3", "notes", ""),
		hostedRecord("/d4", "notes", ""),
		hostedRecord("/gone", "gone", ""),
		s3Record("/s3dir", "data", "https://s3.example", "eu-north-1", ""),
	)
	admin := r.addS3("", "eu-north-1")
	admin.listErr = errors.New("the S3 API refused the request")

	result, line := r.jsonSpaceList(t, "--endpoint", "https://s3.example")
	if result.Type != "space.list" || result.SchemaVersion != 1 || result.Page != 1 || result.PageSize != 50 || result.Total != 4 || result.HasNext {
		t.Fatalf("record = %+v, want one versioned complete page of 4 targets", result)
	}
	if len(result.Groups) != 2 {
		t.Fatalf("groups = %d, want the hosted group and the S3 group", len(result.Groups))
	}
	hosted := result.Groups[0]
	if hosted.Kind != "hosted" || hosted.Endpoint != DefaultHostedEndpoint || hosted.Account != "ada@example.test" || hosted.Default != "notes" {
		t.Fatalf("hosted group = %+v, want its identity and default", hosted)
	}
	if len(hosted.Hints) != 1 || !strings.Contains(hosted.Hints[0], `"gone"`) {
		t.Fatalf("hosted hints = %v, want the unlisted target's hint", hosted.Hints)
	}
	if got := strings.Join(rowNames(hosted.Rows), ","); got != "gone,notes,team" {
		t.Fatalf("hosted rows = %v, want the sorted names", got)
	}
	if gone := hosted.Rows[0]; gone.Reachable || gone.Owner != "" || gone.Access != "" || strings.Join(gone.Directories, ",") != "/gone" {
		t.Fatalf("unreachable row = %+v, want no listing facts", gone)
	}
	notes := hosted.Rows[1]
	if !notes.Reachable || !notes.Default || notes.Owner != "ada@example.test" || notes.Access != "write" {
		t.Fatalf("default row = %+v, want the listing's owner and access", notes)
	}
	if strings.Join(notes.Directories, ",") != "/d1,/d2,/d3,+1" {
		t.Fatalf("directories = %v, want the three-plus-count cap", notes.Directories)
	}
	if team := hosted.Rows[2]; !team.Reachable || team.Default || team.Directories == nil || len(team.Directories) != 0 {
		t.Fatalf("other row = %+v, want an empty directories array and no default mark", team)
	}

	s3 := result.Groups[1]
	if s3.Kind != "s3" || s3.Endpoint != "https://s3.example" || s3.Default != "" || len(s3.Hints) != 1 {
		t.Fatalf("s3 group = %+v, want its identity and the failed-listing hint", s3)
	}
	if got := strings.Join(rowNames(s3.Rows), ","); got != "data" {
		t.Fatalf("s3 rows = %v, want the recorded target", got)
	}
	if data := s3.Rows[0]; data.Reachable || data.Owner != "" || data.Access != "" {
		t.Fatalf("degraded s3 row = %+v, want no listing facts", data)
	}
	if strings.Contains(line, s3AccessKeyID) || strings.Contains(line, "secret") {
		t.Fatalf("record %q carries a credential", line)
	}

	warning, rest := strings.CutSuffix(r.errOut.String(), "\n")
	if !rest || strings.Contains(warning, "\n") {
		t.Fatalf("stderr = %q, want exactly one normalized warning", r.errOut.String())
	}
	var diagnostic map[string]any
	if err := json.Unmarshal([]byte(warning), &diagnostic); err != nil {
		t.Fatalf("stderr %q is not one JSON record: %v", warning, err)
	}
	if diagnostic["type"] != "warning" || diagnostic["code"] != "LISTING_INCOMPLETE" || diagnostic["schema_version"] != float64(1) {
		t.Fatalf("warning = %v, want the normalized listing warning", diagnostic)
	}
}

// TestSpaceJSONIsNonInteractive proves SpaceList.4 and J4: a terminal and
// readable stdin change nothing, the picker never opens, and a positional
// selection or create is refused in JSON mode without changing the default.
func TestSpaceJSONIsNonInteractive(t *testing.T) {
	r := newLoginRig(t)
	r.loginOnce(t, loginToken, []sitetest.Space{notesSpace, teamSpace}, "--space", "notes")
	r.terminal, r.answer = OnTerminal, unreadStdin{t}
	doer := newCountingDoer()
	r.doer = doer

	result, _ := r.jsonSpaceList(t)
	if result.Total != 2 || r.errOut.String() != "" {
		t.Fatalf("record = %+v, stderr %q; want a listing and no picker or prompt", result, r.errOut.String())
	}

	r.out.Reset()
	for _, args := range [][]string{{"notes"}, {"new", "fresh"}} {
		err := r.space(t, args...)
		if err == nil || !strings.Contains(err.Error(), "query commands and pull or commit") {
			t.Fatalf("space %v = %v, want the JSON refusal", args, err)
		}
	}
	if r.out.String() != "" {
		t.Fatalf("stdout = %q, want no result for a refused operation", r.out.String())
	}
	if got := r.defaultSpace(t, DefaultHostedEndpoint); got != "notes" {
		t.Fatalf("default space = %q, want it unchanged", got)
	}
	if got := doer.count("POST /cli/v1/spaces"); got != 0 {
		t.Fatalf("a create was attempted %d times in JSON mode", got)
	}
}

// TestSpaceTextCompatibility proves SpaceList.5 and J7: without JSON and
// without the page flags the complete listing and the picker are unchanged,
// and a page is a non-interactive window of the same rows.
func TestSpaceTextCompatibility(t *testing.T) {
	r := newLoginRig(t)
	r.loginOnce(t, loginToken, []sitetest.Space{notesSpace, teamSpace}, "--space", "notes")
	want := hostedHost + "* notes  write  ada@example.test\n  team  read  bob@example.test\n"
	if err := r.space(t); err != nil {
		t.Fatalf("space = %v", err)
	}
	if r.out.String() != want {
		t.Fatalf("stdout = %q, want the unchanged complete listing %q", r.out.String(), want)
	}

	r.out.Reset()
	r.errOut.Reset()
	r.terminal, r.answer = OnTerminal, typed("q\n")
	if err := r.space(t); err != nil {
		t.Fatalf("space on a terminal = %v", err)
	}
	if r.out.String() != "" || !strings.Contains(r.errOut.String(), "Nothing was changed") {
		t.Fatalf("stdout %q, stderr %q; want the unchanged picker", r.out.String(), r.errOut.String())
	}

	r.out.Reset()
	r.errOut.Reset()
	if err := r.space(t, "--page", "2", "--page-size", "1"); err != nil {
		t.Fatalf("space --page 2 --page-size 1 = %v", err)
	}
	wantPage := hostedHost + "  team  read  bob@example.test\npage 2, 1 rows per page, 2 targets\n"
	if r.out.String() != wantPage {
		t.Fatalf("stdout = %q, want the second page %q", r.out.String(), wantPage)
	}
	if r.errOut.String() != "" {
		t.Fatalf("stderr = %q, want no picker on a page", r.errOut.String())
	}
}
