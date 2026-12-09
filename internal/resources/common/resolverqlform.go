package common

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// WarnResolverQLForm returns a warning for each planned ResolverQL text that
// selects the same assets as a stored text, but in another form.
//
// After an import, the state has the text that the server stores. If the
// configuration writes the same query in another form, the plan shows a
// change of resolver_ql. OpenTofu does no semantic equality during a plan, and
// a plan value must be the configured value. So the provider cannot remove
// that change. The warning tells the user that the apply changes no
// selection, and gives the stored text to put in the configuration.
//
// plan and state are the selections of the plan and of the state. A text in
// the plan that is also in the state, in any position, gets no warning. The
// caller leaves out a text that is unknown.
func WarnResolverQLForm(ctx context.Context, plan, state []Selection) diag.Diagnostics {
	var diags diag.Diagnostics
	stored := map[string]bool{}
	for _, s := range state {
		stored[s.Text] = true
	}
	planned := map[string]bool{}
	for _, p := range plan {
		planned[p.Text] = true
	}
	for _, p := range plan {
		if p.Text == "" || stored[p.Text] {
			continue
		}
		for _, s := range state {
			if s.Text == "" || planned[s.Text] || !ResolverQLEqual(ctx, p.Text, s.Text) {
				continue
			}
			diags.AddAttributeWarning(p.Path, "The resolver_ql has another form than the stored text",
				fmt.Sprintf("The configured ResolverQL text %q selects the same assets as the stored text %q. "+
					"The apply changes no selection. To remove this change from the plan, "+
					"write the stored text in the configuration:\n\n%s", p.Text, s.Text, s.Text))
			break
		}
	}
	return diags
}
