package fakeapi

import (
	"context"
	"slices"
	"strings"

	"buf.build/gen/go/getsynq/api/grpc/go/synq/users/v1/usersv1grpc"
	usersv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/users/v1"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// A user is a member of the workspace if it has a role. A user with no role
// stays in the fake, as the real server keeps the account.

type usersSrv struct {
	usersv1grpc.UnimplementedUsersServiceServer
	s *Server
}

// PutUser stores a copy of u as it is. If u has no id or no etag, the fake
// sets one. If u has no identities, the fake sets "synq:<id>" and "email:<email>".
func (s *Server) PutUser(u *usersv1.User) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u = clone(u)
	if u.Id == "" {
		u.Id = uuid.NewString()
	}
	if u.Etag == "" {
		u.Etag = s.nextEtag()
	}
	if len(u.Identities) == 0 {
		u.Identities = []string{"synq:" + u.Id, "email:" + u.Email}
	}
	s.users[u.Id] = u
}

// User returns a copy of the stored user with the email, member or not.
func (s *Server) User(email string) (*usersv1.User, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if u := s.userByEmail(email); u != nil {
		return clone(u), true
	}
	return nil, false
}

// SetCaller sets the user id of the caller. BatchSetUserRoles refuses a
// change of the roles of the caller with PERMISSION_DENIED.
func (s *Server) SetCaller(userID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.callerUserID = userID
}

// userByEmail returns the user with the email, member or not. The caller holds s.mu.
func (s *Server) userByEmail(email string) *usersv1.User {
	for _, u := range s.users {
		if strings.EqualFold(u.Email, email) {
			return u
		}
	}
	return nil
}

// member returns the member that identity names, or nil. The caller holds s.mu.
func (s *Server) member(identity string) *usersv1.User {
	for _, u := range s.users {
		if len(u.Roles) > 0 && slices.ContainsFunc(u.Identities, func(i string) bool { return strings.EqualFold(i, identity) }) {
			return u
		}
	}
	return nil
}

func normalRoles(roles []usersv1.UserRole) []usersv1.UserRole {
	out := slices.Clone(roles)
	slices.Sort(out)
	return slices.Compact(out)
}

func (u *usersSrv) GetByEmail(_ context.Context, req *usersv1.GetByEmailRequest) (*usersv1.GetByEmailResponse, error) {
	s := u.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if m := s.member("email:" + req.Email); m != nil {
		return &usersv1.GetByEmailResponse{User: clone(m)}, nil
	}
	return &usersv1.GetByEmailResponse{}, nil
}

func (u *usersSrv) BatchSetUserRoles(_ context.Context, req *usersv1.BatchSetUserRolesRequest) (*usersv1.BatchSetUserRolesResponse, error) {
	s := u.s
	s.mu.Lock()
	defer s.mu.Unlock()

	type change struct {
		entry   *usersv1.UserRolesEntry
		user    *usersv1.User // nil if the call creates the user
		outcome usersv1.UserRolesOutcome
	}
	var changes []change
	seen := map[string]bool{}
	for i, e := range req.Users {
		prefix, value, _ := strings.Cut(e.Identity, ":")
		switch prefix {
		case "synq", "email", "slack", "msteams":
		default:
			return nil, invalid("users[%d].identity: the prefix of %q is not supported", i, e.Identity)
		}
		c := change{entry: e, user: s.member(e.Identity)}
		switch {
		case c.user == nil && prefix != "email":
			return nil, status.Errorf(codes.NotFound, "users[%d].identity: %q names no member", i, e.Identity)
		case c.user == nil:
			c.user = s.userByEmail(value)
			c.outcome = usersv1.UserRolesOutcome_USER_ROLES_OUTCOME_ADDED_TO_WORKSPACE
			if c.user == nil && !req.DryRun {
				c.outcome = usersv1.UserRolesOutcome_USER_ROLES_OUTCOME_USER_CREATED
			}
		case slices.Equal(normalRoles(c.user.Roles), normalRoles(e.Roles)):
			c.outcome = usersv1.UserRolesOutcome_USER_ROLES_OUTCOME_UNCHANGED
		default:
			c.outcome = usersv1.UserRolesOutcome_USER_ROLES_OUTCOME_ROLES_CHANGED
		}
		key := e.Identity
		if c.user != nil {
			key = c.user.Id
			if c.user.Id == s.callerUserID {
				return nil, status.Errorf(codes.PermissionDenied, "users[%d]: the caller cannot change its own roles", i)
			}
		}
		if seen[key] {
			return nil, invalid("users[%d].identity: two entries name the same user", i)
		}
		seen[key] = true
		changes = append(changes, c)
	}

	resp := &usersv1.BatchSetUserRolesResponse{}
	for _, c := range changes {
		var out *usersv1.User
		switch {
		case req.DryRun && c.user == nil:
			_, email, _ := strings.Cut(c.entry.Identity, ":")
			out = &usersv1.User{Email: email, FirstName: c.entry.FirstName, LastName: c.entry.LastName, Roles: normalRoles(c.entry.Roles)}
		case req.DryRun:
			out = clone(c.user)
			out.Roles = normalRoles(c.entry.Roles)
		default:
			usr := c.user
			if usr == nil {
				_, email, _ := strings.Cut(c.entry.Identity, ":")
				id := uuid.NewString()
				usr = &usersv1.User{
					Id: id, Email: email, FirstName: c.entry.FirstName, LastName: c.entry.LastName,
					Identities: []string{"synq:" + id, "email:" + email},
					Status:     usersv1.UserStatus_USER_STATUS_SETUP_PENDING,
					CreatedAt:  timestamppb.Now(),
				}
				s.users[id] = usr
			}
			if c.outcome != usersv1.UserRolesOutcome_USER_ROLES_OUTCOME_UNCHANGED {
				usr.Roles = normalRoles(c.entry.Roles)
				usr.Etag = s.nextEtag()
			}
			out = clone(usr)
		}
		resp.Results = append(resp.Results, &usersv1.UserRolesResult{Identity: c.entry.Identity, User: out, Outcome: c.outcome})
	}
	return resp, nil
}

func (u *usersSrv) RemoveUserRole(_ context.Context, req *usersv1.RemoveUserRoleRequest) (*usersv1.RemoveUserRoleResponse, error) {
	s := u.s
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.member(req.Identity)
	if m == nil {
		// As the real server: a user who is not a member is no error, and the
		// response has no user.
		return &usersv1.RemoveUserRoleResponse{}, nil
	}
	if i := slices.Index(m.Roles, req.Role); i >= 0 {
		m.Roles = slices.Delete(m.Roles, i, i+1)
		m.Etag = s.nextEtag()
	}
	if len(m.Roles) == 0 {
		// The last role removed the user from the workspace.
		return &usersv1.RemoveUserRoleResponse{}, nil
	}
	return &usersv1.RemoveUserRoleResponse{User: clone(m)}, nil
}
