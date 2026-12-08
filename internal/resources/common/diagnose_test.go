package common

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestParseFieldPath(t *testing.T) {
	cases := []struct {
		in   string
		want path.Path
		ok   bool
	}{
		{"title", path.Root("title"), true},
		{"contacts.contacts[0].slack.channel", path.Root("contacts").AtName("contacts").AtListIndex(0).AtName("slack").AtName("channel"), true},
		{"labels[\"team\"]", path.Root("labels").AtMapKey("team"), true},
		{"labels[team].value", path.Root("labels").AtMapKey("team").AtName("value"), true},
		{"a[1][2]", path.Root("a").AtListIndex(1).AtListIndex(2), true},
		{"", path.Empty(), false},
		{"[0]", path.Empty(), false},
		{"a[0", path.Empty(), false},
	}
	for _, c := range cases {
		got, ok := ParseFieldPath(c.in)
		if ok != c.ok || (ok && !got.Equal(c.want)) {
			t.Errorf("ParseFieldPath(%q) = %v, %v; want %v, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestStripPrefix(t *testing.T) {
	m := StripPrefix("owner", "ownership")
	if p, ok := m("owner.title"); !ok || !p.Equal(path.Root("title")) {
		t.Errorf("owner.title = %v, %v", p, ok)
	}
	if p, ok := m("ownership.selection.query.name"); !ok || !p.Equal(path.Root("selection").AtName("query").AtName("name")) {
		t.Errorf("ownership.selection.query.name = %v, %v", p, ok)
	}
	if _, ok := m("owner"); ok {
		t.Error("the bare wrapper must not map")
	}
	if p, ok := m("etag"); !ok || !p.Equal(path.Root("etag")) {
		t.Errorf("etag = %v, %v", p, ok)
	}
}

func badRequest(t *testing.T, c codes.Code, msg string, fields ...string) error {
	t.Helper()
	br := &errdetails.BadRequest{}
	for _, f := range fields {
		br.FieldViolations = append(br.FieldViolations, &errdetails.BadRequest_FieldViolation{Field: f, Description: "bad " + f})
	}
	st, err := status.New(c, msg).WithDetails(br)
	if err != nil {
		t.Fatal(err)
	}
	return st.Err()
}

func TestDiagnoseNil(t *testing.T) {
	if d := Diagnose("x", nil, nil); d.HasError() || len(d) != 0 {
		t.Fatalf("got %v", d)
	}
}

func TestDiagnosePlainError(t *testing.T) {
	d := Diagnose("create the owner", errors.New("boom"), nil)
	if len(d) != 1 || d[0].Summary() != "Cannot create the owner" || d[0].Detail() != "boom" {
		t.Fatalf("got %v", d)
	}
}

func TestDiagnoseCodeAndHint(t *testing.T) {
	cases := map[codes.Code]string{
		codes.Aborted:          "refresh",
		codes.PermissionDenied: "scope",
		codes.Unauthenticated:  "QUALITY_CLIENT_ID",
		codes.AlreadyExists:    "tofu import",
		codes.Unavailable:      "Try again later",
	}
	for c, hint := range cases {
		err := fmt.Errorf("wrapped: %w", status.Error(c, "server says no"))
		d := Diagnose("update the owner", err, nil)
		if len(d) != 1 || d[0].Severity() != diag.SeverityError {
			t.Fatalf("%v: got %v", c, d)
		}
		detail := d[0].Detail()
		for _, want := range []string{codeName(c), "server says no", hint} {
			if !strings.Contains(detail, want) {
				t.Errorf("%v: detail %q does not contain %q", c, detail, want)
			}
		}
	}
}

func TestDiagnoseFieldViolations(t *testing.T) {
	err := badRequest(t, codes.InvalidArgument, "invalid request", "owner.title", "owner.contacts.contacts[1].slack.channel")
	d := Diagnose("create the owner", err, StripPrefix("owner"))
	if len(d) != 2 {
		t.Fatalf("want 2 attribute diagnostics, got %v", d)
	}
	wantPaths := []path.Path{
		path.Root("title"),
		path.Root("contacts").AtName("contacts").AtListIndex(1).AtName("slack").AtName("channel"),
	}
	for i, dd := range d {
		wp, ok := dd.(diag.DiagnosticWithPath)
		if !ok {
			t.Fatalf("diagnostic %d has no path", i)
		}
		if !wp.Path().Equal(wantPaths[i]) {
			t.Errorf("path %d = %v, want %v", i, wp.Path(), wantPaths[i])
		}
		if !strings.Contains(dd.Detail(), "INVALID_ARGUMENT") {
			t.Errorf("detail %q does not name the code", dd.Detail())
		}
	}
}

func TestDiagnoseUnmappedViolation(t *testing.T) {
	err := badRequest(t, codes.InvalidArgument, "invalid request", "owner.title", "owner")
	d := Diagnose("create the owner", err, StripPrefix("owner"))
	if len(d) != 2 {
		t.Fatalf("want an attribute error and a general error, got %v", d)
	}
	general := d[1]
	if _, ok := general.(diag.DiagnosticWithPath); ok {
		t.Fatal("the general error must have no path")
	}
	if !strings.Contains(general.Detail(), "- owner: bad owner") {
		t.Errorf("detail %q does not list the unmapped violation", general.Detail())
	}
}

func TestIsCode(t *testing.T) {
	if !IsCode(fmt.Errorf("x: %w", status.Error(codes.NotFound, "")), codes.NotFound) {
		t.Error("wrapped NOT_FOUND")
	}
	if IsCode(nil, codes.OK) || IsCode(errors.New("x"), codes.NotFound) {
		t.Error("false positive")
	}
}
