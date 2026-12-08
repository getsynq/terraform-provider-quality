package fakeapi_test

import (
	"context"
	"strings"
	"testing"

	servicesv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/alerts/services/v2"
	templatesv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/alerts/templates/v2"
	alertsv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/alerts/v2"
	dataproductsv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/dataproducts/v2"
	membersv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/domains/members/v1"
	domainsv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/domains/v2"
	resolvev1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/resolve/v1"
	entitiesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/entities/v1"
	ownersv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/owners/v1"
	queriesv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/queries/v1"
	usersv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/users/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/getsynq/terraform-provider-quality/internal/fakeapi"
)

const tofu = "opentofu"

func wantCode(t *testing.T, err error, want codes.Code) {
	t.Helper()
	if got := status.Code(err); got != want {
		t.Fatalf("code = %v, want %v (error: %v)", got, want, err)
	}
}

// must returns v. An error stops the test with a panic, as a function with
// a multi-value argument cannot also take t.
func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestOwnerEtagAndPartialMerge(t *testing.T) {
	_, c := fakeapi.Start(t)
	ctx := context.Background()
	owners := c.Owners()

	created := must(owners.UpsertOwner(ctx, &ownersv1.UpsertOwnerRequest{
		Id:       "o1",
		Title:    proto.String("Finance"),
		Contacts: &ownersv1.ContactList{Contacts: []*ownersv1.Contact{{ContactMethod: &ownersv1.Contact_Email{Email: &ownersv1.EmailContact{RecipientEmails: []string{"alice@example.com"}}}}}},
	})).Owner
	if created.Etag == "" || created.EntityId != "owner-o1" {
		t.Fatalf("owner = %v", created)
	}

	// An update with only the title keeps the contacts.
	updated := must(owners.UpsertOwner(ctx, &ownersv1.UpsertOwnerRequest{
		Id: "owner-o1", Title: proto.String("Finance analytics"), Etag: &created.Etag,
	})).Owner
	if updated.Title != "Finance analytics" || len(updated.Contacts) != 1 || updated.Etag == created.Etag {
		t.Fatalf("owner = %v", updated)
	}

	// The old etag is stale.
	_, err := owners.UpsertOwner(ctx, &ownersv1.UpsertOwnerRequest{Id: "o1", Title: proto.String("x"), Etag: &created.Etag})
	wantCode(t, err, codes.Aborted)
	_, err = owners.DeleteOwner(ctx, &ownersv1.DeleteOwnerRequest{Id: "o1", Etag: &created.Etag})
	wantCode(t, err, codes.Aborted)

	got := must(owners.BatchGetOwners(ctx, &ownersv1.BatchGetOwnersRequest{Ids: []string{"o1", "missing"}})).Owners
	if len(got) != 1 || got["o1"].Etag != updated.Etag {
		t.Fatalf("BatchGetOwners = %v", got)
	}

	must(owners.DeleteOwner(ctx, &ownersv1.DeleteOwnerRequest{Id: "o1"}))
	// A delete of an unknown owner succeeds.
	must(owners.DeleteOwner(ctx, &ownersv1.DeleteOwnerRequest{Id: "o1"}))
}

func TestOwnerNamespace(t *testing.T) {
	f, c := fakeapi.Start(t)
	ctx := context.Background()
	owners := c.Owners()
	f.PutOwner(&ownersv1.Owner{Id: "app", Title: "App owner"})
	f.PutOwner(&ownersv1.Owner{Id: "other", Title: "Other", ConfigNamespace: proto.String("synqcli")})

	// validate_only checks and writes nothing.
	must(owners.UpsertOwner(ctx, &ownersv1.UpsertOwnerRequest{Id: "app", Title: proto.String("New"), ConfigNamespace: proto.String(tofu), ValidateOnly: true}))
	if o, _ := f.Owner("app"); o.Title != "App owner" || o.ConfigNamespace != nil {
		t.Fatalf("validate_only wrote %v", o)
	}

	// An owner with no namespace is adopted.
	adopted := must(owners.UpsertOwner(ctx, &ownersv1.UpsertOwnerRequest{Id: "app", ConfigNamespace: proto.String(tofu)})).Owner
	if adopted.GetConfigNamespace() != tofu {
		t.Fatalf("namespace = %q", adopted.GetConfigNamespace())
	}
	// A write with no namespace to an adopted owner is refused.
	_, err := owners.UpsertOwner(ctx, &ownersv1.UpsertOwnerRequest{Id: "app", Title: proto.String("x")})
	wantCode(t, err, codes.FailedPrecondition)

	// Another namespace is refused, also with validate_only and on delete.
	_, err = owners.UpsertOwner(ctx, &ownersv1.UpsertOwnerRequest{Id: "other", ConfigNamespace: proto.String(tofu), ValidateOnly: true})
	wantCode(t, err, codes.FailedPrecondition)
	if !strings.Contains(status.Convert(err).Message(), `"synqcli"`) {
		t.Fatalf("message does not name the namespace: %v", err)
	}
	_, err = owners.DeleteOwner(ctx, &ownersv1.DeleteOwnerRequest{Id: "other", ConfigNamespace: proto.String(tofu)})
	wantCode(t, err, codes.FailedPrecondition)

	// A take over with the wrong expected namespace is refused, with the right one it succeeds.
	_, err = owners.UpsertOwner(ctx, &ownersv1.UpsertOwnerRequest{Id: "other", ConfigNamespace: proto.String(tofu), ExpectedConfigNamespace: proto.String("dbt")})
	wantCode(t, err, codes.FailedPrecondition)
	taken := must(owners.UpsertOwner(ctx, &ownersv1.UpsertOwnerRequest{Id: "other", ConfigNamespace: proto.String(tofu), ExpectedConfigNamespace: proto.String("synqcli")})).Owner
	if taken.GetConfigNamespace() != tofu {
		t.Fatalf("namespace = %q", taken.GetConfigNamespace())
	}

	// Ownerships are checked against the namespace of the owner.
	f.PutOwner(&ownersv1.Owner{Id: "cli", Title: "CLI", ConfigNamespace: proto.String("synqcli")})
	sel := &ownersv1.OwnershipSelection{Selection: &ownersv1.OwnershipSelection_DataproductId{DataproductId: "dp"}}
	_, err = owners.UpsertOwnership(ctx, &ownersv1.UpsertOwnershipRequest{Id: "os1", OwnerId: "cli", Selection: sel, ConfigNamespace: proto.String(tofu)})
	wantCode(t, err, codes.FailedPrecondition)
	must(owners.UpsertOwnership(ctx, &ownersv1.UpsertOwnershipRequest{Id: "os1", OwnerId: "app", Selection: sel, ConfigNamespace: proto.String(tofu), ValidateOnly: true}))
	if _, ok := f.Ownership("os1"); ok {
		t.Fatal("validate_only wrote the ownership")
	}
	f.PutOwnership(&ownersv1.Ownership{Id: "os2", OwnerId: "cli", Selection: sel})
	_, err = owners.DeleteOwnership(ctx, &ownersv1.DeleteOwnershipRequest{Id: "os2", ConfigNamespace: proto.String(tofu)})
	wantCode(t, err, codes.FailedPrecondition)
	// Moving an ownership away from an owner of another namespace is refused.
	_, err = owners.UpsertOwnership(ctx, &ownersv1.UpsertOwnershipRequest{Id: "os2", OwnerId: "app", Selection: sel, ConfigNamespace: proto.String(tofu)})
	wantCode(t, err, codes.FailedPrecondition)
}

func TestLegacyServerIgnoresNamespaceAndValidateOnly(t *testing.T) {
	f, c := fakeapi.Start(t)
	f.SetLegacy(true)
	ctx := context.Background()
	f.PutOwner(&ownersv1.Owner{Id: "cli", Title: "CLI", ConfigNamespace: proto.String("synqcli")})

	o := must(c.Owners().UpsertOwner(ctx, &ownersv1.UpsertOwnerRequest{Id: "cli", Title: proto.String("Changed"), ConfigNamespace: proto.String(tofu), ValidateOnly: true})).Owner
	if o.Title != "Changed" || o.GetConfigNamespace() != "synqcli" {
		t.Fatalf("owner = %v", o)
	}
	if stored, _ := f.Owner("cli"); stored.Title != "Changed" {
		t.Fatal("the legacy server did not write with validate_only")
	}
}

func TestOwnershipReplacesAlertAndRendersResolverQl(t *testing.T) {
	f, c := fakeapi.Start(t)
	ctx := context.Background()
	f.PutOwner(&ownersv1.Owner{Id: "o1", Title: "Owner"})
	owners := c.Owners()

	query := &ownersv1.OwnershipSelection{Selection: &ownersv1.OwnershipSelection_Query{Query: &ownersv1.OwnershipQuery{Name: "Finance", ResolverQl: "in_folder( 'finance' )"}}}
	first := must(owners.UpsertOwnership(ctx, &ownersv1.UpsertOwnershipRequest{
		Id: "os1", OwnerId: "o1", Selection: query, Alert: &ownersv1.AlertConfig{NotifyUpstream: true},
	})).Ownership
	if got := first.Selection.GetQuery().RenderedResolverQl; got != `in_folder("finance")` {
		t.Fatalf("rendered_resolver_ql = %q", got)
	}
	second := must(owners.UpsertOwnership(ctx, &ownersv1.UpsertOwnershipRequest{Id: "os1", OwnerId: "o1", Selection: query, Etag: &first.Etag})).Ownership
	if second.Alert != nil {
		t.Fatalf("alert = %v, want it replaced", second.Alert)
	}
	_, err := owners.UpsertOwnership(ctx, &ownersv1.UpsertOwnershipRequest{Id: "os2", OwnerId: "missing", Selection: query})
	wantCode(t, err, codes.NotFound)

	tr := must(c.Queries().TranslateResolverQl(ctx, &queriesv1.TranslateResolverQlRequest{ResolverQl: "in_folder(\"finance\")"}))
	if tr.RenderedResolverQl != `in_folder("finance")` {
		t.Fatalf("TranslateResolverQl = %q", tr.RenderedResolverQl)
	}
	_, err = c.Queries().TranslateResolverQl(ctx, &queriesv1.TranslateResolverQlRequest{ResolverQl: "in_folder("})
	wantCode(t, err, codes.InvalidArgument)
}

func TestCanonicalResolverQl(t *testing.T) {
	for in, want := range map[string]string{
		`  in_folder( 'finance' )  `:              `in_folder("finance")`,
		"with_type(\"TABLE\" ,'VIEW')\n and  x()": `with_type("TABLE", "VIEW") and x()`,
		`name("a  b")`:                            `name("a  b")`,
		`name('it\'s')`:                           `name("it's")`,
	} {
		got, err := fakeapi.CanonicalResolverQl(in)
		if err != nil || got != want {
			t.Errorf("CanonicalResolverQl(%q) = %q, %v; want %q", in, got, err, want)
		}
		again, _ := fakeapi.CanonicalResolverQl(got)
		if again != got {
			t.Errorf("not idempotent: %q -> %q", got, again)
		}
	}
}

func TestDataproduct(t *testing.T) {
	f, c := fakeapi.Start(t)
	ctx := context.Background()
	dps := c.Dataproducts()

	def := &dataproductsv2.DataproductDefinition{Parts: []*dataproductsv2.DataproductDefinition_Part{
		{Part: &dataproductsv2.DataproductDefinition_Part_Query{Query: &dataproductsv2.DataproductQuery{ResolverQl: "with_type( 'TABLE' )"}}},
	}}
	dp := must(dps.Upsert(ctx, &dataproductsv2.UpsertRequest{Id: "dp1", Title: proto.String("Sales"), Description: proto.String("d"), Definition: def, ConfigNamespace: proto.String(tofu)})).Dataproduct
	if dp.Definition.Parts[0].GetQuery().RenderedResolverQl != `with_type("TABLE")` || dp.GetConfigNamespace() != tofu {
		t.Fatalf("data product = %v", dp)
	}
	// Partial merge keeps the description and the definition.
	dp = must(dps.Upsert(ctx, &dataproductsv2.UpsertRequest{Id: "dp1", Title: proto.String("Sales 2"), ConfigNamespace: proto.String(tofu)})).Dataproduct
	if dp.Description != "d" || len(dp.Definition.GetParts()) != 1 {
		t.Fatalf("data product = %v", dp)
	}
	_, err := dps.SetDefinition(ctx, &dataproductsv2.SetDefinitionRequest{Id: "dp1", Definition: def})
	wantCode(t, err, codes.FailedPrecondition)
	_, err = dps.RemoveDefinitionPart(ctx, &dataproductsv2.RemoveDefinitionPartRequest{Id: "dp1", PartId: "part-1", ConfigNamespace: proto.String("dbt")})
	wantCode(t, err, codes.FailedPrecondition)
	dp = must(dps.RemoveDefinitionPart(ctx, &dataproductsv2.RemoveDefinitionPartRequest{Id: "dp1", PartId: "part-1", ConfigNamespace: proto.String(tofu)})).Dataproduct
	if len(dp.Definition.GetParts()) != 0 {
		t.Fatalf("parts = %v", dp.Definition.GetParts())
	}
	_, err = dps.Delete(ctx, &dataproductsv2.DeleteRequest{Id: "dp1"})
	wantCode(t, err, codes.FailedPrecondition)
	must(dps.Delete(ctx, &dataproductsv2.DeleteRequest{Id: "dp1", ConfigNamespace: proto.String(tofu)}))
	must(dps.Delete(ctx, &dataproductsv2.DeleteRequest{Id: "dp1"}))
	if _, ok := f.Dataproduct("dp1"); ok {
		t.Fatal("the data product is not deleted")
	}
}

func TestDomainAndMembers(t *testing.T) {
	_, c := fakeapi.Start(t)
	ctx := context.Background()
	d := must(c.Domains().Upsert(ctx, &domainsv2.UpsertRequest{Id: "d1", Name: proto.String("Finance"), Description: proto.String("x")})).Domain
	d2 := must(c.Domains().Upsert(ctx, &domainsv2.UpsertRequest{Id: "d1", Name: proto.String("Finance 2"), Etag: &d.Etag})).Domain
	if d2.Description != "x" {
		t.Fatalf("domain = %v", d2)
	}
	_, err := c.Domains().Upsert(ctx, &domainsv2.UpsertRequest{Id: "d1", Etag: &d.Etag})
	wantCode(t, err, codes.Aborted)

	m := c.DomainMembers()
	must(m.AddDomainMembers(ctx, &membersv1.AddDomainMembersRequest{DomainId: "d1", UserIds: []string{"u2", "u1"}}))
	must(m.RemoveDomainMembers(ctx, &membersv1.RemoveDomainMembersRequest{DomainId: "d1", UserIds: []string{"u2"}}))
	list := must(m.ListDomainMembers(ctx, &membersv1.ListDomainMembersRequest{DomainId: "d1"})).Memberships
	if len(list) != 1 || list[0].UserId != "u1" {
		t.Fatalf("members = %v", list)
	}

	must(c.Domains().Delete(ctx, &domainsv2.DeleteRequest{Id: "d1"}))
	must(c.Domains().Delete(ctx, &domainsv2.DeleteRequest{Id: "d1"}))
}

func TestAlerts(t *testing.T) {
	f, c := fakeapi.Start(t)
	ctx := context.Background()
	al := c.Alerts()
	kind := &servicesv2.UpsertRequest_SchemaChange{SchemaChange: &alertsv2.SchemaChangeAlert{}}

	created := must(al.Upsert(ctx, &servicesv2.UpsertRequest{Fqn: "tf.a", Name: "A", Kind: kind, ConfigNamespace: proto.String(tofu)}))
	if !created.Created || created.Alert.GetConfigNamespace() != tofu {
		t.Fatalf("alert = %v", created)
	}
	// A person pauses the alert in the app. A write that does not set is_disabled keeps it.
	f.PutAlert(func() *alertsv2.Alert { a, _ := f.Alert("tf.a"); a.IsDisabled = true; a.Etag = ""; return a }())
	up := must(al.Upsert(ctx, &servicesv2.UpsertRequest{Fqn: "tf.a", Name: "A2", Kind: kind, ConfigNamespace: proto.String(tofu)}))
	if up.Created || !up.Alert.IsDisabled || up.Alert.Id != created.Alert.Id {
		t.Fatalf("alert = %v", up)
	}
	_, err := al.Upsert(ctx, &servicesv2.UpsertRequest{Fqn: "tf.a", Name: "A", Kind: kind})
	wantCode(t, err, codes.FailedPrecondition)

	byFqn := &servicesv2.AlertIdentifier{Identifier: &servicesv2.AlertIdentifier_Fqn{Fqn: "tf.a"}}
	got := must(al.BatchGet(ctx, &servicesv2.BatchGetRequest{Identifiers: []*servicesv2.AlertIdentifier{byFqn}})).Alerts
	if got["tf.a"] == nil {
		t.Fatalf("BatchGet = %v", got)
	}
	_, err = al.Delete(ctx, &servicesv2.DeleteRequest{Identifier: byFqn})
	wantCode(t, err, codes.FailedPrecondition)
	must(al.Delete(ctx, &servicesv2.DeleteRequest{Identifier: byFqn, ConfigNamespace: proto.String(tofu)}))
	_, err = al.Delete(ctx, &servicesv2.DeleteRequest{Identifier: byFqn, ConfigNamespace: proto.String(tofu)})
	wantCode(t, err, codes.NotFound)
}

func TestAlertAdoptionAndBlockNames(t *testing.T) {
	_, c := fakeapi.Start(t)
	ctx := context.Background()
	al := c.Alerts()
	kind := &servicesv2.UpsertRequest_SchemaChange{SchemaChange: &alertsv2.SchemaChangeAlert{}}

	// An alert of the app has no namespace. A write with a namespace adopts it.
	must(al.Upsert(ctx, &servicesv2.UpsertRequest{Fqn: "app.a", Name: "A", Kind: kind}))
	adopted := must(al.Upsert(ctx, &servicesv2.UpsertRequest{Fqn: "app.a", Name: "A", Kind: kind, ConfigNamespace: proto.String(tofu)}))
	if adopted.Alert.GetConfigNamespace() != tofu {
		t.Fatalf("alert = %v, want it adopted", adopted.Alert)
	}
	// A deploy with no namespace stores "". Another namespace cannot write it.
	must(al.Upsert(ctx, &servicesv2.UpsertRequest{Fqn: "cli.a", Name: "A", Kind: kind, ConfigNamespace: proto.String("")}))
	_, err := al.Upsert(ctx, &servicesv2.UpsertRequest{Fqn: "cli.a", Name: "A", Kind: kind, ConfigNamespace: proto.String(tofu)})
	wantCode(t, err, codes.FailedPrecondition)
	// A take over needs the stored namespace, and an alert that exists.
	_, err = al.Upsert(ctx, &servicesv2.UpsertRequest{Fqn: "cli.a", Name: "A", Kind: kind, ConfigNamespace: proto.String(tofu), ExpectedConfigNamespace: proto.String("other")})
	wantCode(t, err, codes.FailedPrecondition)
	_, err = al.Upsert(ctx, &servicesv2.UpsertRequest{Fqn: "new.a", Name: "A", Kind: kind, ConfigNamespace: proto.String(tofu), ExpectedConfigNamespace: proto.String("")})
	wantCode(t, err, codes.FailedPrecondition)
	// validate_only writes nothing.
	dry := must(al.Upsert(ctx, &servicesv2.UpsertRequest{Fqn: "cli.a", Name: "B", Kind: kind, ConfigNamespace: proto.String(tofu), ExpectedConfigNamespace: proto.String(""), ValidateOnly: true}))
	if dry.Alert.GetConfigNamespace() != tofu || dry.Alert.GetName() != "B" {
		t.Fatalf("validate_only response = %v", dry.Alert)
	}
	cli := &servicesv2.AlertIdentifier{Identifier: &servicesv2.AlertIdentifier_Fqn{Fqn: "cli.a"}}
	if a := must(al.BatchGet(ctx, &servicesv2.BatchGetRequest{Identifiers: []*servicesv2.AlertIdentifier{cli}})).Alerts["cli.a"]; a.GetName() != "A" || a.GetConfigNamespace() != "" {
		t.Fatalf("stored alert = %v, want no change after validate_only", a)
	}
	taken := must(al.Upsert(ctx, &servicesv2.UpsertRequest{Fqn: "cli.a", Name: "A", Kind: kind, ConfigNamespace: proto.String(tofu), ExpectedConfigNamespace: proto.String("")}))
	if taken.Alert.GetConfigNamespace() != tofu || taken.Alert.GetEtag() == "" {
		t.Fatalf("take over = %v", taken.Alert)
	}
	// The kind is fixed.
	_, err = al.Upsert(ctx, &servicesv2.UpsertRequest{Fqn: "app.a", Name: "A", ConfigNamespace: proto.String(tofu),
		Kind: &servicesv2.UpsertRequest_IncidentLifecycle{IncidentLifecycle: &alertsv2.IncidentLifecycleAlert{}}})
	wantCode(t, err, codes.FailedPrecondition)

	tpl := &templatesv2.AlertTemplate{Body: &templatesv2.AlertTemplate_Structured{Structured: &templatesv2.StructuredTemplate{
		Summary:      []*templatesv2.TemplateBlock{{Content: "x"}, {Name: proto.String("mine"), Content: "y"}},
		IssueDetails: []*templatesv2.TemplateBlock{{Content: "x"}},
	}}}
	// Only an issue alert stores the template.
	issue := &servicesv2.UpsertRequest_IssueLifecycle{IssueLifecycle: &alertsv2.IssueLifecycleAlert{}}
	named := must(al.Upsert(ctx, &servicesv2.UpsertRequest{Fqn: "issue.a", Name: "A", Kind: issue, ConfigNamespace: proto.String(tofu), Template: tpl}))
	st := named.Alert.GetTemplate().GetStructured()
	if n := st.GetSummary()[0].GetName(); n == "" || n != st.GetIssueDetails()[0].GetName() || st.GetSummary()[1].GetName() != "mine" {
		t.Fatalf("template = %v, want one server name for the block x", st)
	}
}

func TestUsers(t *testing.T) {
	f, c := fakeapi.Start(t)
	ctx := context.Background()
	users := c.Users()
	f.PutUser(&usersv1.User{Id: "admin", Email: "admin@example.com", Roles: []usersv1.UserRole{usersv1.UserRole_USER_ROLE_ADMIN}})
	f.SetCaller("admin")

	empty := must(users.GetByEmail(ctx, &usersv1.GetByEmailRequest{Email: "alice@example.com"}))
	if empty.User != nil {
		t.Fatalf("GetByEmail = %v, want an empty response", empty)
	}

	entry := &usersv1.UserRolesEntry{Identity: "email:alice@example.com", Roles: []usersv1.UserRole{usersv1.UserRole_USER_ROLE_ANALYST}}
	dry := must(users.BatchSetUserRoles(ctx, &usersv1.BatchSetUserRolesRequest{Users: []*usersv1.UserRolesEntry{entry}, DryRun: true}))
	if dry.Results[0].Outcome != usersv1.UserRolesOutcome_USER_ROLES_OUTCOME_ADDED_TO_WORKSPACE {
		t.Fatalf("dry run = %v", dry)
	}
	if _, ok := f.User("alice@example.com"); ok {
		t.Fatal("the dry run wrote the user")
	}
	res := must(users.BatchSetUserRoles(ctx, &usersv1.BatchSetUserRolesRequest{Users: []*usersv1.UserRolesEntry{entry}}))
	if res.Results[0].Outcome != usersv1.UserRolesOutcome_USER_ROLES_OUTCOME_USER_CREATED ||
		res.Results[0].User.Status != usersv1.UserStatus_USER_STATUS_SETUP_PENDING {
		t.Fatalf("result = %v", res)
	}
	again := must(users.BatchSetUserRoles(ctx, &usersv1.BatchSetUserRolesRequest{Users: []*usersv1.UserRolesEntry{entry}}))
	if again.Results[0].Outcome != usersv1.UserRolesOutcome_USER_ROLES_OUTCOME_UNCHANGED {
		t.Fatalf("result = %v", again)
	}

	_, err := users.BatchSetUserRoles(ctx, &usersv1.BatchSetUserRolesRequest{Users: []*usersv1.UserRolesEntry{{Identity: "synq:admin"}}})
	wantCode(t, err, codes.PermissionDenied)
	_, err = users.BatchSetUserRoles(ctx, &usersv1.BatchSetUserRolesRequest{Users: []*usersv1.UserRolesEntry{entry, entry}})
	wantCode(t, err, codes.InvalidArgument)

	must(users.RemoveUserRole(ctx, &usersv1.RemoveUserRoleRequest{Identity: "email:alice@example.com", Role: usersv1.UserRole_USER_ROLE_ANALYST}))
	if got := must(users.GetByEmail(ctx, &usersv1.GetByEmailRequest{Email: "alice@example.com"})); got.User != nil {
		t.Fatalf("the last role did not remove the user: %v", got)
	}
}

func TestResolveIdentifiers(t *testing.T) {
	f, c := fakeapi.Start(t)
	ctx := context.Background()
	table := &entitiesv1.Identifier{Id: &entitiesv1.Identifier_SnowflakeTable{SnowflakeTable: &entitiesv1.SnowflakeTableIdentifier{Account: "a", Database: "db", Schema: "s", Table: "t"}}}
	f.PutEntity("snowflake-conn::db::s::t", table)
	missing := &entitiesv1.Identifier{Id: &entitiesv1.Identifier_SynqPath{SynqPath: &entitiesv1.SynqPathIdentifier{Path: "nothing"}}}

	plain := must(c.Resolve().BatchResolveIdentifiers(ctx, &resolvev1.BatchResolveIdentifiersRequest{Ids: []*entitiesv1.Identifier{table}}))
	if r := plain.ResolvedIdentifiers[0]; r.SynqPath != "snowflake-conn::db::s::t" || r.Exists != nil {
		t.Fatalf("resolved = %v", r)
	}
	checked := must(c.Resolve().BatchResolveIdentifiers(ctx, &resolvev1.BatchResolveIdentifiersRequest{Ids: []*entitiesv1.Identifier{table, missing}, CheckExistence: true}))
	if !checked.ResolvedIdentifiers[0].GetExists() || checked.ResolvedIdentifiers[1].Exists == nil || checked.ResolvedIdentifiers[1].GetExists() {
		t.Fatalf("resolved = %v", checked)
	}
}

func TestFailNextAndRequests(t *testing.T) {
	f, c := fakeapi.Start(t)
	ctx := context.Background()
	const method = "/synq.owners.v1.OwnersService/BatchGetOwners"
	f.FailNext(method, status.Error(codes.Unavailable, "try again"))

	_, err := c.Owners().BatchGetOwners(ctx, &ownersv1.BatchGetOwnersRequest{Ids: []string{"o1"}})
	wantCode(t, err, codes.Unavailable)
	must(c.Owners().BatchGetOwners(ctx, &ownersv1.BatchGetOwnersRequest{Ids: []string{"o1"}}))
	if n := len(f.Requests(method)); n != 2 {
		t.Fatalf("requests = %d, want 2", n)
	}
}

func TestUnimplementedTellsToUpgrade(t *testing.T) {
	_, c := fakeapi.Start(t)
	_, err := c.Owners().ListOwners(context.Background(), &ownersv1.ListOwnersRequest{})
	wantCode(t, err, codes.Unimplemented)
	if !strings.Contains(status.Convert(err).Message(), "Upgrade the provider") {
		t.Fatalf("message = %v", err)
	}
}
