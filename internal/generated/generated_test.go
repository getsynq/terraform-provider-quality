package generated_test

import (
	"context"
	"testing"

	ownersv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/owners/v1"
	synqv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/v1"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"google.golang.org/protobuf/proto"

	"github.com/getsynq/terraform-provider-quality/internal/generated/integration"
	"github.com/getsynq/terraform-provider-quality/internal/generated/owner"
	"github.com/getsynq/terraform-provider-quality/internal/generated/ownership"
)

func TestSchemasAreValid(t *testing.T) {
	for name, s := range map[string]schema.Schema{
		"quality_owner":       owner.Schema(),
		"quality_ownership":   ownership.Schema(),
		"quality_integration": integration.Schema(),
	} {
		if diags := s.ValidateImplementation(context.Background()); diags.HasError() {
			t.Errorf("%s: %v", name, diags)
		}
	}
}

const ownerID = "6a1f0d2e-3c55-4d1c-9b2e-0f8f5b1c2d3e"

func TestOwnerReadThenWrite(t *testing.T) {
	ctx := context.Background()
	contacts := []*ownersv1.Contact{
		ownersv1.Contact_builder{Slack: ownersv1.SlackChannelContact_builder{
			Channel: "#finance-data",
			Mentions: []*ownersv1.SlackMention{
				ownersv1.SlackMention_builder{User: ownersv1.SlackUserMention_builder{SlackId: "U1"}.Build()}.Build(),
			},
		}.Build()}.Build(),
		ownersv1.Contact_builder{Users: ownersv1.UserContact_builder{UserEmails: []string{"alice@example.com"}}.Build()}.Build(),
	}
	read := ownersv1.Owner_builder{
		Id:              ownerID,
		EntityId:        "owner-" + ownerID,
		Title:           "Finance analytics",
		Contacts:        contacts,
		Etag:            "e1",
		ConfigNamespace: proto.String("opentofu"),
	}.Build()

	var m owner.Model
	if diags := m.FromProto(ctx, read); diags.HasError() {
		t.Fatalf("%v", diags)
	}
	if m.EntityId.ValueString() != "owner-"+ownerID || m.ConfigNamespace.ValueString() != "opentofu" {
		t.Errorf("model = %+v", m)
	}
	got, diags := m.ToProto(ctx)
	if diags.HasError() {
		t.Fatalf("%v", diags)
	}
	want := ownersv1.UpsertOwnerRequest_builder{
		Id:              ownerID,
		Title:           proto.String("Finance analytics"),
		Contacts:        ownersv1.ContactList_builder{Contacts: contacts}.Build(),
		Etag:            proto.String("e1"),
		ConfigNamespace: proto.String("opentofu"),
	}.Build()
	if !proto.Equal(want, got) {
		t.Errorf("upsert:\nwant %v\ngot  %v", want, got)
	}
}

func TestOwnerWithoutContactsSendsEmptyList(t *testing.T) {
	ctx := context.Background()
	var m owner.Model
	if diags := m.FromProto(ctx, ownersv1.Owner_builder{Id: ownerID, Title: "t"}.Build()); diags.HasError() {
		t.Fatalf("%v", diags)
	}
	if m.Contacts.IsNull() || len(m.Contacts.Elements()) != 0 {
		t.Fatalf("contacts = %v, want an empty list", m.Contacts)
	}
	got, diags := m.ToProto(ctx)
	if diags.HasError() {
		t.Fatalf("%v", diags)
	}
	if !got.HasContacts() || len(got.GetContacts().GetContacts()) != 0 {
		t.Errorf("contacts = %v, want a present empty list", got.GetContacts())
	}
}

func TestOwnershipReadThenWrite(t *testing.T) {
	ctx := context.Background()
	alert := ownersv1.AlertConfig_builder{
		Severities:     []synqv1.Severity{synqv1.Severity_SEVERITY_ERROR},
		NotifyUpstream: true,
		IsDisabled:     true,
	}.Build()
	read := ownersv1.Ownership_builder{
		Id:      "0b9e7a52-0a3c-4f0e-8d0f-3f5f2b8f6c11",
		OwnerId: ownerID,
		Selection: ownersv1.OwnershipSelection_builder{Query: ownersv1.OwnershipQuery_builder{
			Name:               "Finance marts",
			ResolverQl:         "ignored on read",
			RenderedResolverQl: `in_folder("finance")`,
		}.Build()}.Build(),
		Alert: alert,
		Etag:  "e2",
	}.Build()

	var m ownership.Model
	if diags := m.FromProto(ctx, read); diags.HasError() {
		t.Fatalf("%v", diags)
	}
	got, diags := m.ToProto(ctx)
	if diags.HasError() {
		t.Fatalf("%v", diags)
	}
	want := ownersv1.UpsertOwnershipRequest_builder{
		Id:      read.GetId(),
		OwnerId: ownerID,
		Selection: ownersv1.OwnershipSelection_builder{Query: ownersv1.OwnershipQuery_builder{
			Name:       "Finance marts",
			ResolverQl: `in_folder("finance")`,
		}.Build()}.Build(),
		Alert: alert,
		Etag:  proto.String("e2"),
	}.Build()
	if !proto.Equal(want, got) {
		t.Errorf("upsert:\nwant %v\ngot  %v", want, got)
	}
}
