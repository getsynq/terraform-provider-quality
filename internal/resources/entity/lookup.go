package entity

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	coordinatesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/coordinates/v1"
	resolvev1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/resolve/v1"
	entitiesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/v1"
	platformsv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/platforms/v1"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/getsynq/terraform-provider-quality/internal/client"
	"github.com/getsynq/terraform-provider-quality/internal/protoschema"
	"github.com/getsynq/terraform-provider-quality/internal/resources/common"
)

// The attributes of the lookup by SQL name. They are the field names of
// synq.entities.coordinates.v1.BatchIdsByCoordinatesRequest and DatabaseCoordinates.
const (
	sqlFqnAttr       = "sql_fqn"
	connectionIDAttr = "connection_id"
	platformAttr     = "data_platform_type"
)

// selectorNames returns the names of the attributes that name an asset:
// sql_fqn first, then the identifier arms.
func selectorNames() []string {
	names := []string{sqlFqnAttr}
	for _, a := range arms {
		names = append(names, a.name)
	}
	return names
}

// selectorAttributes returns the attributes that name one asset. The
// quality_entity data source has them at the top. They are in a function, so
// that another data source can take a list of them.
func selectorAttributes() map[string]schema.Attribute {
	attrs := map[string]schema.Attribute{
		sqlFqnAttr: schema.StringAttribute{
			Optional: true,
			Description: "The SQL name of a table or view, for example `analytics.finance.orders`. " +
				"The server looks for tables with this name in every integration.",
		},
		connectionIDAttr: schema.StringAttribute{
			Optional: true,
			Computed: true,
			Description: "The id of the integration of the table. Set it only together with `sql_fqn`, " +
				"if tables in more than one integration have the same name. " +
				"If the configuration does not set it, the data source returns the id of the integration of the asset. " +
				"It is null if the asset is not a table or a view.",
		},
		platformAttr: schema.StringAttribute{
			Optional: true,
			Description: "The data platform of the table. Set it only together with `sql_fqn`, " +
				"if tables on more than one data platform have the same name.\n\nKnown values: " +
				knownValues(platformsv1.DataPlatformType(0).Descriptor()) + ".",
		},
	}
	for _, a := range arms {
		nested := map[string]schema.Attribute{}
		for name, desc := range a.fields {
			nested[name] = schema.StringAttribute{Optional: true, Description: desc}
		}
		attrs[a.name] = schema.SingleNestedAttribute{
			Optional:    true,
			Description: a.description + " Set either `sql_fqn` or one identifier attribute.",
			Attributes:  nested,
		}
	}
	return attrs
}

func knownValues(ed protoreflect.EnumDescriptor) string {
	values := protoschema.EnumValues(ed)
	for i, v := range values {
		values[i] = "`" + v + "`"
	}
	return strings.Join(values, ", ")
}

// selector names one asset: an identifier arm, or a SQL name with its
// optional narrowing attributes.
type selector struct {
	id           *entitiesv1.Identifier // nil for a SQL name
	fqn          string
	connectionID string
	platform     string
	// name is the attribute that names the asset, attr its path.
	name  string
	attr  path.Path
	label string
}

// selectorFromValues builds the selector from the attribute values of one
// object. base is the path of the object. ok is false if a value is unknown:
// then the check waits for the apply.
func selectorFromValues(values map[string]attr.Value, base path.Path) (sel selector, ok bool, diags diag.Diagnostics) {
	at := func(name string) path.Path {
		if len(base.Steps()) == 0 {
			return path.Root(name)
		}
		return base.AtName(name)
	}
	var set []string
	for _, name := range append(selectorNames(), connectionIDAttr, platformAttr) {
		v, found := values[name]
		if !found || v == nil {
			continue
		}
		if v.IsUnknown() {
			return sel, false, nil
		}
		if !v.IsNull() && name != connectionIDAttr && name != platformAttr {
			set = append(set, name)
		}
	}
	names := make([]string, 0, len(selectorNames()))
	for _, n := range selectorNames() {
		names = append(names, "`"+n+"`")
	}
	detail := "Set exactly one of these attributes: " + strings.Join(names, ", ") + "."
	switch len(set) {
	case 0:
		diags.AddAttributeError(base, "Missing identifier of the asset", "The configuration sets no identifier. "+detail)
		return sel, false, diags
	case 1:
	default:
		diags.AddAttributeError(at(set[1]), "Too many identifiers of the asset",
			fmt.Sprintf("The configuration sets %s. %s", strings.Join(set, " and "), detail))
		return sel, false, diags
	}
	name := set[0]
	sel.name = name
	sel.attr = at(name)
	str := func(n string) string {
		if s, isStr := values[n].(types.String); isStr && !s.IsNull() {
			return s.ValueString()
		}
		return ""
	}
	if name == sqlFqnAttr {
		sel.fqn = str(sqlFqnAttr)
		sel.connectionID = str(connectionIDAttr)
		sel.platform = str(platformAttr)
		sel.label = fmt.Sprintf("sql_fqn %q", sel.fqn)
		return sel, true, diags
	}
	for _, n := range []string{connectionIDAttr, platformAttr} {
		if str(n) != "" {
			diags.AddAttributeError(at(n), "Attribute needs sql_fqn",
				fmt.Sprintf("Set `%s` only together with `sql_fqn`. The configuration sets `%s`.", n, name))
		}
	}
	if diags.HasError() {
		return sel, false, diags
	}
	obj, isObj := values[name].(types.Object)
	if !isObj {
		diags.AddAttributeError(sel.attr, "Unexpected value", "The attribute is not an object. Report this bug.")
		return sel, false, diags
	}
	id := &entitiesv1.Identifier{}
	m := id.ProtoReflect()
	fd := armDescriptor(name)
	sub := m.NewField(fd).Message()
	var parts []string
	for _, field := range slices.Sorted(maps.Keys(obj.Attributes())) {
		s, isStr := obj.Attributes()[field].(types.String)
		if !isStr || s.IsNull() {
			continue
		}
		if s.IsUnknown() {
			return sel, false, diags
		}
		sub.Set(sub.Descriptor().Fields().ByName(protoreflect.Name(field)), protoreflect.ValueOfString(s.ValueString()))
		parts = append(parts, fmt.Sprintf("%s = %q", field, s.ValueString()))
	}
	m.Set(fd, protoreflect.ValueOfMessage(sub))
	sel.id = id
	sel.label = fmt.Sprintf("%s { %s }", name, strings.Join(parts, ", "))
	return sel, true, diags
}

// resolved is an asset that a selector names.
type resolved struct {
	entityID   string
	identities []string
	// connectionID is the connection_id of the table that a SQL name found.
	// It is "" for an identifier arm.
	connectionID string
}

// resolveSelectors finds the asset of each selector. It sends at most one
// BatchIdsByCoordinates and one BatchResolveIdentifiers. Each error names the
// attribute of its selector.
func resolveSelectors(ctx context.Context, c *client.Client, sels []selector) ([]resolved, diag.Diagnostics) {
	ids := make([]*entitiesv1.Identifier, len(sels))
	connections := make([]string, len(sels))
	for i, s := range sels {
		ids[i] = s.id
	}

	// A SQL name gives an entity id. The synq_path arm carries it into the
	// resolve call, which checks that the asset exists and gives its identity group.
	tables, diags := findTables(ctx, c, sels)
	if diags.HasError() {
		return nil, diags
	}
	for i, t := range tables {
		if t != nil {
			connections[i] = t.GetConnectionId()
			ids[i] = &entitiesv1.Identifier{Id: &entitiesv1.Identifier_SynqPath{
				SynqPath: &entitiesv1.SynqPathIdentifier{Path: candidateEntityID(t)},
			}}
		}
	}

	out, err := c.Resolve().BatchResolveIdentifiers(ctx, &resolvev1.BatchResolveIdentifiersRequest{
		Ids:            ids,
		CheckExistence: true,
	})
	if err != nil {
		action := "find the asset"
		if len(sels) == 1 {
			action += " " + sels[0].label
		} else {
			action += "s"
		}
		return nil, common.Diagnose(action, err, func(field string) (path.Path, bool) {
			return mapResolveField(field, sels)
		})
	}
	res := out.GetResolvedIdentifiers()
	if len(res) != len(sels) {
		diags.AddError("Unexpected response",
			fmt.Sprintf("The Coalesce Quality API resolved %d identifiers for a request of %d. Report this bug.", len(res), len(sels)))
		return nil, diags
	}
	result := make([]resolved, len(sels))
	for i, r := range res {
		s := sels[i]
		// A server that does not check the existence does not set exists.
		if r.Exists != nil && !r.GetExists() {
			diags.AddAttributeError(s.attr, "Asset not found",
				fmt.Sprintf("The Coalesce Quality workspace has no asset for %s. "+
					"Check the identifier, or wait until the integration of the asset ingests it.", s.label))
			continue
		}
		entityID := r.GetId().GetEntityId()
		if entityID == "" {
			diags.AddAttributeError(s.attr, "No entity id",
				fmt.Sprintf("The Coalesce Quality API returned no entity id for %s. Report this bug.", s.label))
			continue
		}
		identities := []string{}
		for _, id := range r.GetIdentities() {
			if e := id.GetEntityId(); e != "" && !slices.Contains(identities, e) {
				identities = append(identities, e)
			}
		}
		result[i] = resolved{entityID: entityID, identities: identities, connectionID: connections[i]}
	}
	if diags.HasError() {
		return nil, diags
	}
	return result, diags
}

// findTables finds the table of each selector with a SQL name, in one
// BatchIdsByCoordinates call. The result has the index of sels. It is nil for
// a selector with an identifier arm. Each error names the attribute of its
// selector, and the read fails if a SQL name gives no table or more than one.
func findTables(ctx context.Context, c *client.Client, sels []selector) ([]*coordinatesv1.DatabaseCoordinates, diag.Diagnostics) {
	var diags diag.Diagnostics
	tables := make([]*coordinatesv1.DatabaseCoordinates, len(sels))
	var fqns []string
	for _, s := range sels {
		if s.id == nil && !slices.Contains(fqns, s.fqn) {
			fqns = append(fqns, s.fqn)
		}
	}
	if len(fqns) == 0 {
		return tables, diags
	}
	out, err := c.Coordinates().BatchIdsByCoordinates(ctx, &coordinatesv1.BatchIdsByCoordinatesRequest{SqlFqn: fqns})
	if err != nil {
		return nil, common.Diagnose("find the tables by sql_fqn", err, func(field string) (path.Path, bool) {
			i, ok := fieldIndex(field, "sql_fqn")
			if !ok || i >= len(fqns) {
				return path.Empty(), false
			}
			for _, s := range sels {
				if s.id == nil && s.fqn == fqns[i] {
					return s.attr, true
				}
			}
			return path.Empty(), false
		})
	}
	candidates := map[string][]*coordinatesv1.DatabaseCoordinates{}
	for i, m := range out.GetMatchedCoordinates() {
		key := m.GetSqlFqn()
		if key == "" && i < len(fqns) {
			key = fqns[i]
		}
		candidates[key] = append(candidates[key], m.GetCandidates()...)
	}
	for i, s := range sels {
		if s.id != nil {
			continue
		}
		cand, d := pickCandidate(s, candidates[s.fqn])
		diags.Append(d...)
		if !d.HasError() {
			tables[i] = cand
		}
	}
	if diags.HasError() {
		return nil, diags
	}
	return tables, diags
}

// pickCandidate selects the table of a SQL name. connection_id and
// data_platform_type narrow the candidates. It returns the selected table,
// or an error.
func pickCandidate(s selector, candidates []*coordinatesv1.DatabaseCoordinates) (*coordinatesv1.DatabaseCoordinates, diag.Diagnostics) {
	var diags diag.Diagnostics
	if len(candidates) == 0 {
		diags.AddAttributeError(s.attr, "Asset not found",
			fmt.Sprintf("The Coalesce Quality workspace has no table or view with the SQL name %q. "+
				"Check the name, or wait until the integration of the table ingests it.", s.fqn))
		return nil, diags
	}
	var matches []*coordinatesv1.DatabaseCoordinates
	for _, c := range candidates {
		if s.connectionID != "" && c.GetConnectionId() != s.connectionID {
			continue
		}
		if s.platform != "" && c.GetDataPlatformType().String() != s.platform {
			continue
		}
		matches = append(matches, c)
	}
	if len(matches) == 1 {
		if candidateEntityID(matches[0]) == "" {
			diags.AddAttributeError(s.attr, "No entity id",
				fmt.Sprintf("The Coalesce Quality API returned no entity id for the table %q. Report this bug.", s.fqn))
		}
		return matches[0], diags
	}
	list := make([]string, len(candidates))
	for i, c := range candidates {
		list[i] = fmt.Sprintf("- connection_id = %q, data_platform_type = %q, instance_name = %q",
			c.GetConnectionId(), c.GetDataPlatformType().String(), c.GetInstanceName())
	}
	if len(matches) == 0 {
		diags.AddAttributeError(s.attr, "Asset not found",
			fmt.Sprintf("No table with the SQL name %q has the connection_id and data_platform_type of the configuration. "+
				"These tables have the name:\n%s", s.fqn, strings.Join(list, "\n")))
		return nil, diags
	}
	diags.AddAttributeError(s.attr, "More than one table has the SQL name",
		fmt.Sprintf("Tables of more than one integration have the SQL name %q. "+
			"Set `connection_id` or `data_platform_type` to select one of them:\n%s", s.fqn, strings.Join(list, "\n")))
	return nil, diags
}

// candidateEntityID returns the entity id of a table that BatchIdsByCoordinates
// found. If the candidate has more than one identifier, the identifier of the
// warehouse table wins: its arm name ends with `_table`. Else the first
// identifier with an entity id wins.
func candidateEntityID(c *coordinatesv1.DatabaseCoordinates) string {
	oneof := identifierOneof()
	first := ""
	for _, id := range c.GetIdentifiers() {
		e := id.GetEntityId()
		if e == "" {
			continue
		}
		if first == "" {
			first = e
		}
		if fd := id.ProtoReflect().WhichOneof(oneof); fd != nil && strings.HasSuffix(string(fd.Name()), "_table") {
			return e
		}
	}
	return first
}

func identifierOneof() protoreflect.OneofDescriptor {
	return (&entitiesv1.Identifier{}).ProtoReflect().Descriptor().Oneofs().ByName("id")
}

// fieldIndex parses a field path such as "sql_fqn[2]" and returns 2.
func fieldIndex(field, name string) (int, bool) {
	rest, ok := strings.CutPrefix(field, name+"[")
	if !ok {
		return 0, false
	}
	end := strings.IndexByte(rest, ']')
	if end < 0 {
		return 0, false
	}
	i, err := strconv.Atoi(rest[:end])
	return i, err == nil
}

// mapResolveField maps a field path of a server violation, for example
// "ids[0].snowflake_table.table", to the attribute path of the selector.
func mapResolveField(field string, sels []selector) (path.Path, bool) {
	i, ok := fieldIndex(field, "ids")
	if !ok || i >= len(sels) {
		return path.Empty(), false
	}
	s := sels[i]
	if s.id == nil {
		return s.attr, true
	}
	_, rest, _ := strings.Cut(field, "].")
	parts := strings.Split(rest, ".")
	if len(parts) == 0 || parts[0] != s.name {
		return s.attr, true
	}
	if len(parts) == 2 {
		return s.attr.AtName(parts[1]), true
	}
	return s.attr, true
}
