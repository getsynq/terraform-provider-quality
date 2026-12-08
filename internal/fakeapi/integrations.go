package fakeapi

import (
	"context"

	integrationsv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/integrations/v1"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// The integration RPCs copy these rules of the API:
//
//   - The server makes the id.
//   - A read masks each secret: the field is present and empty.
//   - An update merges the config into the stored config. A field that the
//     request omits keeps its value, and an empty string or an empty list does
//     not clear it. A list that the request sets replaces the stored list.
//   - An update of another config type fails with FAILED_PRECONDITION.
//   - Update and delete check the etag. Enable and disable change it, and
//     are no-ops if the integration is in that state already.
//   - A Snowflake key pair with no keys gets a generated key pair, and its
//     public key is in the outputs. A BigQuery integration gets a service
//     account email in the outputs. Only the responses of CreateIntegration
//     and UpdateIntegration have the outputs. A read has none.

// secretFields are the names of the secret string fields of the integration
// configs. The fake masks them on reads.
var secretFields = map[protoreflect.Name]bool{
	"password":               true,
	"token":                  true,
	"service_account_key":    true,
	"private_key_secret":     true,
	"private_key_passphrase": true,
	"client_secret":          true,
	"secret_access_key":      true,
	"access_token":           true,
}

// FakePublicKey is the public key of a key pair that the fake generates. Like
// the server, it is base64 with no PEM header and footer.
const FakePublicKey = "MIICIjANBgkqhkiG9w0BAQEFAAOCAg8AMIICCgKCAgEAfake"

// FakeServiceAccountEmail is the service account of a BigQuery integration.
const FakeServiceAccountEmail = "workspace@quality-fake.iam.gserviceaccount.com"

// mask clears each set secret field of m and of its messages. The field stays
// present, as on the API.
func mask(m protoreflect.Message) {
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		switch {
		case fd.Kind() == protoreflect.StringKind && !fd.IsList() && !fd.IsMap() && secretFields[fd.Name()]:
			m.Set(fd, protoreflect.ValueOfString(""))
		case fd.Kind() == protoreflect.MessageKind && !fd.IsList() && !fd.IsMap():
			mask(v.Message())
		}
		return true
	})
}

// masked returns the integration as a read returns it: the secrets masked and
// no outputs.
func masked(in *integrationsv1.Integration) *integrationsv1.Integration {
	out := withOutputs(in)
	out.ClearOutputs()
	return out
}

// withOutputs returns the integration as a write returns it: the secrets
// masked.
func withOutputs(in *integrationsv1.Integration) *integrationsv1.Integration {
	out := clone(in)
	mask(out.ProtoReflect())
	return out
}

// mergeConfig applies the merge rule of the API to dst: a field that src sets
// replaces the field of dst, and a message that both set merges. A list that
// src sets replaces the stored list. An empty list or an empty string (out of
// a oneof) in src does not change dst, as the API maps them to unset.
func mergeConfig(dst, src protoreflect.Message) {
	src.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		switch {
		case fd.IsMap():
			dst.Set(fd, v)
		case fd.IsList():
			if v.List().Len() > 0 {
				dst.Set(fd, v)
			}
		case fd.Kind() == protoreflect.MessageKind:
			if fd.Message().FullName() != "google.protobuf.Duration" && dst.Has(fd) {
				mergeConfig(dst.Mutable(fd).Message(), v.Message())
			} else {
				dst.Set(fd, v)
			}
		case fd.Kind() == protoreflect.StringKind && v.String() == "" && (fd.ContainingOneof() == nil || fd.ContainingOneof().IsSynthetic()):
		default:
			dst.Set(fd, v)
		}
		return true
	})
}

func configType(c *integrationsv1.IntegrationConfig) protoreflect.Name {
	m := c.ProtoReflect()
	fd := m.WhichOneof(m.Descriptor().Oneofs().ByName("config"))
	if fd == nil {
		return ""
	}
	return fd.Name()
}

// setOutputs sets the outputs that the API generates for the config.
func setOutputs(in *integrationsv1.Integration) {
	c := in.GetConfig()
	switch {
	case c.HasSnowflake() && c.GetSnowflake().HasKeyPair() && c.GetSnowflake().GetKeyPair().GetPrivateKeySecret() == "" &&
		c.GetSnowflake().GetKeyPair().GetPublicKey() == "":
		kp := c.GetSnowflake().GetKeyPair()
		kp.SetPublicKey(FakePublicKey)
		kp.SetPrivateKeySecret("fake-private-key")
		in.SetOutputs(integrationsv1.IntegrationOutputs_builder{
			Snowflake: integrationsv1.SnowflakeOutputs_builder{PublicKey: FakePublicKey}.Build(),
		}.Build())
	case c.HasBigquery():
		in.SetOutputs(integrationsv1.IntegrationOutputs_builder{
			Bigquery: integrationsv1.BigQueryOutputs_builder{ServiceAccountEmail: FakeServiceAccountEmail}.Build(),
		}.Build())
	default:
		in.ClearOutputs()
	}
}

// findIntegration returns the index of the integration. The caller holds s.mu.
func (s *Server) findIntegration(id string) int {
	for i, in := range s.integrations {
		if in.GetId() == id {
			return i
		}
	}
	return -1
}

// IntegrationConfig returns the stored config of an integration with its
// secrets, or nil if the integration does not exist.
func (s *Server) IntegrationConfig(id string) *integrationsv1.IntegrationConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.findIntegration(id); i >= 0 {
		return clone(s.integrations[i].GetConfig())
	}
	return nil
}

// ListIntegrations returns the stored integrations. It applies the disabled filter.
func (i *integrationsSrv) ListIntegrations(_ context.Context, req *integrationsv1.ListIntegrationsRequest) (*integrationsv1.ListIntegrationsResponse, error) {
	s := i.s
	s.mu.Lock()
	defer s.mu.Unlock()
	resp := &integrationsv1.ListIntegrationsResponse{}
	for _, in := range s.integrations {
		if req.Disabled != nil && in.GetDisabled() != req.GetDisabled() {
			continue
		}
		resp.Integrations = append(resp.Integrations, masked(in))
	}
	return resp, nil
}

func (i *integrationsSrv) CreateIntegration(_ context.Context, req *integrationsv1.CreateIntegrationRequest) (*integrationsv1.CreateIntegrationResponse, error) {
	if req.GetTitle() == "" {
		return nil, invalid("title: value is required")
	}
	if configType(req.GetConfig()) == "" {
		return nil, invalid("config: exactly one field is required in oneof [config]")
	}
	s := i.s
	s.mu.Lock()
	defer s.mu.Unlock()
	in := integrationsv1.Integration_builder{
		Id:     uuid.NewString(),
		Title:  req.GetTitle(),
		Etag:   s.nextEtag(),
		Config: clone(req.GetConfig()),
	}.Build()
	setOutputs(in)
	s.integrations = append(s.integrations, in)
	resp := integrationsv1.CreateIntegrationResponse_builder{Integration: withOutputs(in)}.Build()
	in.ClearOutputs()
	return resp, nil
}

func (i *integrationsSrv) GetIntegration(_ context.Context, req *integrationsv1.GetIntegrationRequest) (*integrationsv1.GetIntegrationResponse, error) {
	s := i.s
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := s.findIntegration(req.GetIntegrationId())
	if idx < 0 {
		return nil, notFound("integration", req.GetIntegrationId())
	}
	return integrationsv1.GetIntegrationResponse_builder{Integration: masked(s.integrations[idx])}.Build(), nil
}

func (i *integrationsSrv) UpdateIntegration(_ context.Context, req *integrationsv1.UpdateIntegrationRequest) (*integrationsv1.UpdateIntegrationResponse, error) {
	if configType(req.GetConfig()) == "" {
		return nil, invalid("config: exactly one field is required in oneof [config]")
	}
	if req.Title != nil && req.GetTitle() == "" {
		return nil, invalid("title: value length must be at least 1 characters")
	}
	s := i.s
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := s.findIntegration(req.GetIntegrationId())
	if idx < 0 {
		return nil, notFound("integration", req.GetIntegrationId())
	}
	in := clone(s.integrations[idx])
	if err := checkEtag(req.Etag, in.GetEtag(), true); err != nil {
		return nil, err
	}
	if configType(req.GetConfig()) != configType(in.GetConfig()) {
		return nil, status.Error(codes.FailedPrecondition, "integration type cannot be changed; delete and recreate to switch type")
	}
	if req.Title != nil {
		in.SetTitle(req.GetTitle())
	}
	cfg := in.GetConfig()
	mergeConfig(cfg.ProtoReflect(), clone(req.GetConfig()).ProtoReflect())
	in.SetConfig(cfg)
	in.SetEtag(s.nextEtag())
	setOutputs(in)
	resp := integrationsv1.UpdateIntegrationResponse_builder{Integration: withOutputs(in)}.Build()
	in.ClearOutputs()
	s.integrations[idx] = in
	return resp, nil
}

func (i *integrationsSrv) DeleteIntegration(_ context.Context, req *integrationsv1.DeleteIntegrationRequest) (*integrationsv1.DeleteIntegrationResponse, error) {
	s := i.s
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := s.findIntegration(req.GetIntegrationId())
	if idx < 0 {
		return nil, notFound("integration", req.GetIntegrationId())
	}
	if err := checkEtag(req.Etag, s.integrations[idx].GetEtag(), true); err != nil {
		return nil, err
	}
	s.integrations = append(s.integrations[:idx], s.integrations[idx+1:]...)
	return &integrationsv1.DeleteIntegrationResponse{}, nil
}

func (i *integrationsSrv) setDisabled(id string, disabled bool) (*integrationsv1.Integration, error) {
	s := i.s
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := s.findIntegration(id)
	if idx < 0 {
		return nil, notFound("integration", id)
	}
	in := s.integrations[idx]
	if in.GetDisabled() == disabled {
		return masked(in), nil
	}
	in.SetDisabled(disabled)
	in.SetEtag(s.nextEtag())
	return masked(in), nil
}

func (i *integrationsSrv) EnableIntegration(_ context.Context, req *integrationsv1.EnableIntegrationRequest) (*integrationsv1.EnableIntegrationResponse, error) {
	in, err := i.setDisabled(req.GetIntegrationId(), false)
	if err != nil {
		return nil, err
	}
	return integrationsv1.EnableIntegrationResponse_builder{Integration: in}.Build(), nil
}

func (i *integrationsSrv) DisableIntegration(_ context.Context, req *integrationsv1.DisableIntegrationRequest) (*integrationsv1.DisableIntegrationResponse, error) {
	in, err := i.setDisabled(req.GetIntegrationId(), true)
	if err != nil {
		return nil, err
	}
	return integrationsv1.DisableIntegrationResponse_builder{Integration: in}.Build(), nil
}
