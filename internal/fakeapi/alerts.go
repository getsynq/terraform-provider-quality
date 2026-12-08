package fakeapi

import (
	"context"
	"crypto/sha256"
	"fmt"

	"buf.build/gen/go/getsynq/api/grpc/go/synq/alerts/services/v2/servicesv2grpc"
	servicesv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/alerts/services/v2"
	templatesv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/alerts/templates/v2"
	alertsv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/alerts/v2"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// The namespace rule of an alert upsert: a write with a namespace adopts an
// alert with no namespace. If the alert has a namespace, the write must send
// the same value, and an unset value differs from "". The pinned SDK has no
// expected_config_namespace and no validate_only yet (API prerequisite A5).

type alertsSrv struct {
	servicesv2grpc.UnimplementedAlertsServiceServer
	s *Server
}

// PutAlert stores a copy of a as it is. a must have an fqn. If a has no id or
// no etag, the fake sets one.
func (s *Server) PutAlert(a *alertsv2.Alert) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a = clone(a)
	if a.Id == "" {
		a.Id = uuid.NewString()
	}
	if a.Etag == "" {
		a.Etag = s.nextEtag()
	}
	s.alerts[a.GetFqn()] = a
}

// Alert returns a copy of the stored alert with the fqn.
func (s *Server) Alert(fqn string) (*alertsv2.Alert, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.alerts[fqn]
	if !ok {
		return nil, false
	}
	return clone(a), true
}

// setAlertKind copies the kind of req to a and returns the name of the kind.
func setAlertKind(a *alertsv2.Alert, req *servicesv2.UpsertRequest) string {
	switch k := req.Kind.(type) {
	case *servicesv2.UpsertRequest_IssueLifecycle:
		a.SetIssueLifecycle(clone(k.IssueLifecycle))
		return "issue_lifecycle"
	case *servicesv2.UpsertRequest_SchemaChange:
		a.SetSchemaChange(clone(k.SchemaChange))
		return "schema_change"
	case *servicesv2.UpsertRequest_IncidentLifecycle:
		a.SetIncidentLifecycle(clone(k.IncidentLifecycle))
		return "incident_lifecycle"
	}
	return ""
}

// renderTrigger sets the rendered_resolver_ql of the trigger to the canonical
// form of its resolver_ql. As on the server, resolver_ql stays as sent.
func renderTrigger(kind string, a *alertsv2.Alert) error {
	var t *alertsv2.Trigger
	switch {
	case a.HasIssueLifecycle():
		t = a.GetIssueLifecycle().GetTrigger()
	case a.HasSchemaChange():
		t = a.GetSchemaChange().GetTrigger()
	}
	if t == nil || t.GetResolverQl() == "" {
		return nil
	}
	rendered, err := canonicalResolverQl(t.GetResolverQl())
	if err != nil {
		return invalid("%s.trigger.resolver_ql: %v", kind, err)
	}
	t.SetRenderedResolverQl(rendered)
	return nil
}

func storedAlertKind(a *alertsv2.Alert) string {
	switch {
	case a.HasIssueLifecycle():
		return "issue_lifecycle"
	case a.HasSchemaChange():
		return "schema_change"
	case a.HasIncidentLifecycle():
		return "incident_lifecycle"
	}
	return ""
}

func (al *alertsSrv) Upsert(_ context.Context, req *servicesv2.UpsertRequest) (*servicesv2.UpsertResponse, error) {
	s := al.s
	s.mu.Lock()
	defer s.mu.Unlock()

	if req.Fqn == "" {
		return nil, invalid("fqn: value is required")
	}
	stored, exists := s.alerts[req.Fqn]
	if err := checkEtag(req.Etag, stored.GetEtag(), exists); err != nil {
		return nil, err
	}
	next := &alertsv2.Alert{Id: uuid.NewString(), Name: req.Name, Fqn: proto.String(req.Fqn), CreatedAt: timestamppb.Now()}
	kind := setAlertKind(next, req)
	if kind == "" {
		return nil, invalid("kind: exactly one kind is required")
	}
	if err := renderTrigger(kind, next); err != nil {
		return nil, err
	}
	if exists {
		if stored.ConfigNamespace != nil && (req.ConfigNamespace == nil || *stored.ConfigNamespace != *req.ConfigNamespace) {
			return nil, status.Errorf(codes.FailedPrecondition,
				"the alert has the config namespace %s, the request sent %s: they must be equal", nsText(stored.ConfigNamespace), nsText(req.ConfigNamespace))
		}
		if k := storedAlertKind(stored); k != kind {
			return nil, status.Errorf(codes.FailedPrecondition, "the alert is %s, it cannot change to %s", k, kind)
		}
		next.Id = stored.Id
		next.CreatedAt = stored.CreatedAt
		next.IsDisabled = stored.IsDisabled
		next.ConfigNamespace = stored.ConfigNamespace
	}
	if req.Template != nil {
		next.Template = clone(req.Template)
		nameBlocks(next.Template.GetStructured())
	}
	if req.ConfigNamespace != nil {
		next.ConfigNamespace = proto.String(*req.ConfigNamespace)
	}
	if req.IsDisabled != nil {
		next.IsDisabled = *req.IsDisabled
	}
	next.Etag = s.nextEtag()
	s.alerts[req.Fqn] = next
	return &servicesv2.UpsertResponse{Alert: clone(next), Created: !exists}, nil
}

// nameBlocks gives each template block with no name a name, as the server
// does. A block in both tiers with the same content gets one name.
func nameBlocks(t *templatesv2.StructuredTemplate) {
	if t == nil {
		return
	}
	for _, b := range append(append([]*templatesv2.TemplateBlock(nil), t.GetSummary()...), t.GetIssueDetails()...) {
		if !b.HasName() {
			b.SetName(fmt.Sprintf("block-%x", sha256.Sum256([]byte(b.GetContent())))[:14])
		}
	}
}

func nsText(ns *string) string {
	if ns == nil {
		return "unset"
	}
	return fmt.Sprintf("%q", *ns)
}

// findAlert returns the stored alert of an identifier. The caller holds s.mu.
func (s *Server) findAlert(id *servicesv2.AlertIdentifier) (*alertsv2.Alert, string) {
	if fqn := id.GetFqn(); fqn != "" {
		return s.alerts[fqn], fqn
	}
	for _, a := range s.alerts {
		if a.Id == id.GetId() {
			return a, id.GetId()
		}
	}
	return nil, id.GetId()
}

// BatchGet keys each alert of the response by the id or the fqn of its
// identifier in the request.
func (al *alertsSrv) BatchGet(_ context.Context, req *servicesv2.BatchGetRequest) (*servicesv2.BatchGetResponse, error) {
	s := al.s
	s.mu.Lock()
	defer s.mu.Unlock()
	resp := &servicesv2.BatchGetResponse{Alerts: map[string]*alertsv2.Alert{}}
	for _, id := range req.Identifiers {
		if a, key := s.findAlert(id); a != nil {
			resp.Alerts[key] = clone(a)
		}
	}
	return resp, nil
}

func (al *alertsSrv) Delete(_ context.Context, req *servicesv2.DeleteRequest) (*servicesv2.DeleteResponse, error) {
	s := al.s
	s.mu.Lock()
	defer s.mu.Unlock()
	a, key := s.findAlert(req.Identifier)
	if a == nil {
		return nil, notFound("alert", key)
	}
	if err := checkEtag(req.Etag, a.Etag, true); err != nil {
		return nil, err
	}
	delete(s.alerts, a.GetFqn())
	return &servicesv2.DeleteResponse{}, nil
}
