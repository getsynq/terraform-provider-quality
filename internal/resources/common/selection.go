package common

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	queriesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/queries/v1"
	commonv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/v1"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"google.golang.org/protobuf/proto"

	"github.com/getsynq/terraform-provider-quality/internal/client"
)

// The data sources of the asset selection give a ResolverQL text. These
// functions write it in the canonical form of the server, so that the text
// in the state and the rendered text of the server are the same. A string
// literal of ResolverQL takes the escapes of a Go string literal, so
// strconv.Quote writes it.

// StaticPathsQL returns a ResolverQL text that selects the assets with the
// entity ids, in the order of ids.
func StaticPathsQL(ids []string) string {
	if len(ids) == 1 {
		return "static_paths(" + strconv.Quote(ids[0]) + ")"
	}
	return "static_paths(paths=" + quoteList(ids) + ")"
}

// InFolderQL returns a ResolverQL text that selects the assets in the folder
// with the folder entity id. If deep is true, it also selects the assets of
// the sub-folders.
func InFolderQL(folderID string, deep bool) string {
	s := "in_folder(" + StaticPathsQL([]string{folderID})
	if deep {
		s += ", deep=true"
	}
	return s + ")"
}

// WithIntegrationIDsQL returns a ResolverQL text that selects the assets of
// the integration with the id.
func WithIntegrationIDsQL(id string) string {
	return "with_integration_ids(" + strconv.Quote(id) + ")"
}

func quoteList(values []string) string {
	q := make([]string, len(values))
	for i, v := range values {
		q[i] = strconv.Quote(v)
	}
	return "[" + strings.Join(q, ", ") + "]"
}

// Selection is a ResolverQL text of a plan and the path of its attribute.
type Selection struct {
	Path path.Path
	Text string
}

// selectionTimeout limits one ResolveQuery call of WarnEmptySelections.
const selectionTimeout = 15 * time.Second

// WarnEmptySelections sends ResolveQuery with a page size of 1 for each
// selection. If a selection matches no asset, it returns a warning on the
// attribute. The caller leaves out a text that is unknown.
//
// The check runs also if validate_only is off. It never fails the plan:
//   - INVALID_ARGUMENT is the job of the validate_only check, so it gives no
//     second diagnostic;
//   - another error, for example UNAVAILABLE, skips the check with a debug log.
func WarnEmptySelections(ctx context.Context, c *client.Client, sels []Selection) diag.Diagnostics {
	var diags diag.Diagnostics
	if c == nil {
		return diags
	}
	for _, s := range sels {
		if s.Text == "" {
			continue
		}
		empty, err := selectsNothing(ctx, c, s.Text)
		if err != nil {
			tflog.Debug(ctx, "skip the check for an empty selection", map[string]any{
				"attribute": s.Path.String(), "error": err.Error(),
			})
			continue
		}
		if empty {
			diags.AddAttributeWarning(s.Path, "The selection matches no asset",
				fmt.Sprintf("The Coalesce Quality workspace has no asset that the ResolverQL text %q selects. "+
					"Check the text. If it uses a folder or an integration, check that it exists. "+
					"The apply continues, and the selection gets the assets that match it later.", s.Text))
		}
	}
	return diags
}

func selectsNothing(ctx context.Context, c *client.Client, text string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, selectionTimeout)
	defer cancel()
	resp, err := c.Queries().ResolveQuery(ctx, &queriesv1.ResolveQueryRequest{
		Selection:  &queriesv1.ResolveQueryRequest_ResolverQl{ResolverQl: text},
		Pagination: &commonv1.Pagination{PageSize: proto.Int32(1)},
	})
	if err != nil {
		return false, err
	}
	return len(resp.GetEntityIds()) == 0, nil
}
