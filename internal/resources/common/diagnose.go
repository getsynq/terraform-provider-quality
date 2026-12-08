// Package common holds the code that every resource and data source shares:
// the diagnostics of API errors, the namespace guard, the plan check with
// validate_only, the resolverql type and the read helpers.
package common

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// PathMapper maps the field path of a server violation, for example
// "owner.contacts[0].slack.channel", to an attribute path. It returns false if
// the field has no attribute. Then the violation goes into the general
// diagnostic.
type PathMapper func(field string) (path.Path, bool)

// DefaultPathMapper parses the field path as it is. The attribute names are the
// proto field names, so the path is the same in most resources.
func DefaultPathMapper(field string) (path.Path, bool) {
	return ParseFieldPath(field)
}

// StripPrefix returns a PathMapper that removes the first matching prefix from
// the field path, then parses the rest. Use it for the request wrapper:
// StripPrefix("owner") maps "owner.title" to the attribute "title". A field
// without one of the prefixes is parsed as it is.
func StripPrefix(prefixes ...string) PathMapper {
	return func(field string) (path.Path, bool) {
		for _, p := range prefixes {
			if rest, ok := strings.CutPrefix(field, p+"."); ok {
				return ParseFieldPath(rest)
			}
			if field == p {
				return path.Empty(), false
			}
		}
		return ParseFieldPath(field)
	}
}

// ParseFieldPath parses a proto field path in the form of google.rpc.BadRequest
// and protovalidate: names with ".", list indexes as "[0]" and map keys as
// `["key"]` or "[key]".
func ParseFieldPath(field string) (path.Path, bool) {
	if field == "" {
		return path.Empty(), false
	}
	var p path.Path
	started := false
	s := field
	for s != "" {
		switch s[0] {
		case '.':
			s = s[1:]
		case '[':
			end := strings.IndexByte(s, ']')
			if end < 0 || !started {
				return path.Empty(), false
			}
			inner := s[1:end]
			s = s[end+1:]
			if n, err := strconv.ParseInt(inner, 10, 64); err == nil {
				p = p.AtListIndex(int(n))
				continue
			}
			if uq, err := strconv.Unquote(inner); err == nil {
				inner = uq
			}
			p = p.AtMapKey(inner)
		default:
			end := strings.IndexAny(s, ".[")
			if end < 0 {
				end = len(s)
			}
			name := s[:end]
			s = s[end:]
			if !started {
				p = path.Root(name)
				started = true
			} else {
				p = p.AtName(name)
			}
		}
	}
	return p, started
}

// Diagnose turns an API error into diagnostics. action says what failed, for
// example "create the owner". The detail names the gRPC code, the server
// message and what to do. Each field violation of google.rpc.BadRequest that
// mapper maps becomes an attribute error. A nil mapper means DefaultPathMapper.
func Diagnose(action string, err error, mapper PathMapper) diag.Diagnostics {
	return diagnose(diag.SeverityError, action, err, mapper)
}

func diagnose(sev diag.Severity, action string, err error, mapper PathMapper) diag.Diagnostics {
	var diags diag.Diagnostics
	if err == nil {
		return diags
	}
	if mapper == nil {
		mapper = DefaultPathMapper
	}
	summary := "Cannot " + action

	st, ok := status.FromError(err)
	if !ok {
		add(&diags, sev, summary, err.Error())
		return diags
	}

	var unmapped []string
	mapped := 0
	for _, d := range st.Details() {
		br, ok := d.(*errdetails.BadRequest)
		if !ok {
			continue
		}
		for _, v := range br.GetFieldViolations() {
			text := v.GetDescription()
			if text == "" {
				text = v.GetReason()
			}
			if p, ok := mapper(v.GetField()); ok {
				addAt(&diags, sev, p, summary, fmt.Sprintf(
					"The Coalesce Quality API refused the value of this attribute: %s\n\n"+
						"Fix the value in the configuration, then run the plan again. "+
						"Server code: %s. Server field: %s.", text, codeName(st.Code()), v.GetField()))
				mapped++
				continue
			}
			unmapped = append(unmapped, fmt.Sprintf("- %s: %s", v.GetField(), text))
		}
	}

	detail := fmt.Sprintf("The Coalesce Quality API returned %s: %s", codeName(st.Code()), st.Message())
	if len(unmapped) > 0 {
		detail += "\n\nField violations:\n" + strings.Join(unmapped, "\n")
	}
	if hint := hintFor(st.Code()); hint != "" {
		detail += "\n\n" + hint
	}
	if mapped == 0 || len(unmapped) > 0 {
		add(&diags, sev, summary, detail)
	}
	return diags
}

func add(diags *diag.Diagnostics, sev diag.Severity, summary, detail string) {
	if sev == diag.SeverityWarning {
		diags.AddWarning(summary, detail)
		return
	}
	diags.AddError(summary, detail)
}

func addAt(diags *diag.Diagnostics, sev diag.Severity, p path.Path, summary, detail string) {
	if sev == diag.SeverityWarning {
		diags.AddAttributeWarning(p, summary, detail)
		return
	}
	diags.AddAttributeError(p, summary, detail)
}

// codeName gives the code in the form of the gRPC docs, for example
// INVALID_ARGUMENT.
func codeName(c codes.Code) string {
	switch c {
	case codes.OK:
		return "OK"
	case codes.Canceled:
		return "CANCELLED"
	case codes.Unknown:
		return "UNKNOWN"
	case codes.InvalidArgument:
		return "INVALID_ARGUMENT"
	case codes.DeadlineExceeded:
		return "DEADLINE_EXCEEDED"
	case codes.NotFound:
		return "NOT_FOUND"
	case codes.AlreadyExists:
		return "ALREADY_EXISTS"
	case codes.PermissionDenied:
		return "PERMISSION_DENIED"
	case codes.ResourceExhausted:
		return "RESOURCE_EXHAUSTED"
	case codes.FailedPrecondition:
		return "FAILED_PRECONDITION"
	case codes.Aborted:
		return "ABORTED"
	case codes.OutOfRange:
		return "OUT_OF_RANGE"
	case codes.Unimplemented:
		return "UNIMPLEMENTED"
	case codes.Internal:
		return "INTERNAL"
	case codes.Unavailable:
		return "UNAVAILABLE"
	case codes.DataLoss:
		return "DATA_LOSS"
	case codes.Unauthenticated:
		return "UNAUTHENTICATED"
	}
	return c.String()
}

// AbortedHint tells the user what to do after an ABORTED error: the object
// changed after the last read, so the etag is old.
const AbortedHint = "The object changed after the last read. Refresh the state with " +
	"`tofu apply -refresh-only`, or run the plan again without `-refresh=false`. Then apply again."

func hintFor(c codes.Code) string {
	switch c {
	case codes.InvalidArgument, codes.OutOfRange:
		return "Fix the configuration, then run the plan again."
	case codes.FailedPrecondition:
		return "The current objects in the workspace do not allow this change. " +
			"Read the server message, change the configuration or the workspace, then run the plan again."
	case codes.Aborted:
		return AbortedHint
	case codes.NotFound:
		return "The object does not exist in the workspace. Run the plan again: " +
			"the refresh removes a deleted object from the state."
	case codes.AlreadyExists:
		return "An object with this identity exists. Import it with `tofu import`, or change the configuration."
	case codes.PermissionDenied:
		return "The API client does not have the scope for this call. " +
			"Give the client the scope in the Coalesce Quality settings, then run again."
	case codes.Unauthenticated:
		return "The API refused the credentials. Check client_id and client_secret, " +
			"or QUALITY_CLIENT_ID and QUALITY_CLIENT_SECRET, and the region."
	case codes.Unavailable, codes.DeadlineExceeded, codes.ResourceExhausted:
		return "The API is not available now. Try again later."
	case codes.Unimplemented:
		// The client interceptor puts the upgrade hint into the message.
		return ""
	}
	return "If the error stays, report it with the server message."
}

// IsCode tells if err is a gRPC error with code c. It also finds a wrapped
// gRPC error.
func IsCode(err error, c codes.Code) bool {
	return err != nil && status.Code(err) == c
}
