package user_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"buf.build/gen/go/getsynq/api/grpc/go/synq/users/v1/usersv1grpc"
	usersv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/users/v1"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/getsynq/terraform-provider-quality/internal/client"
	"github.com/getsynq/terraform-provider-quality/internal/fakeapi"
	"github.com/getsynq/terraform-provider-quality/internal/provider"
)

const (
	userAddr     = "quality_user.test"
	setRolesRPC  = usersv1grpc.UsersService_BatchSetUserRoles_FullMethodName
	removeRPC    = usersv1grpc.UsersService_RemoveUserRole_FullMethodName
	callerUserID = "caller"
)

// userTestBinary points terraform-plugin-testing to a local OpenTofu or
// Terraform binary. If none is installed, the test is skipped.
func userTestBinary(t *testing.T) {
	t.Helper()
	if os.Getenv("TF_ACC_TERRAFORM_PATH") == "" {
		for _, name := range []string{"tofu", "terraform"} {
			if p, err := exec.LookPath(name); err == nil {
				t.Setenv("TF_ACC_TERRAFORM_PATH", p)
				break
			}
		}
	}
	if os.Getenv("TF_ACC_TERRAFORM_PATH") == "" {
		t.Skip("no tofu or terraform binary in PATH")
	}
	// OpenTofu refuses the default legacy namespace of the test provider
	// address, and finds a provider without a source in its own registry.
	if os.Getenv("TF_ACC_PROVIDER_NAMESPACE") == "" {
		t.Setenv("TF_ACC_PROVIDER_NAMESPACE", "hashicorp")
	}
	if os.Getenv("TF_ACC_PROVIDER_HOST") == "" && strings.Contains(filepath.Base(os.Getenv("TF_ACC_TERRAFORM_PATH")), "tofu") {
		t.Setenv("TF_ACC_PROVIDER_HOST", "registry.opentofu.org")
	}
}

// startUserFake starts the fake API with a caller that is an Admin.
func startUserFake(t *testing.T) (*fakeapi.Server, map[string]func() (tfprotov6.ProviderServer, error)) {
	t.Helper()
	userTestBinary(t)
	fake, c := fakeapi.Start(t)
	fake.PutUser(&usersv1.User{
		Id: callerUserID, Email: "admin@example.com", FirstName: "Ada", LastName: "Admin",
		Roles:  []usersv1.UserRole{usersv1.UserRole_USER_ROLE_ADMIN},
		Status: usersv1.UserStatus_USER_STATUS_ACTIVE,
	})
	fake.SetCaller(callerUserID)
	return fake, userFactories(c)
}

func userFactories(c *client.Client) map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"quality": providerserver.NewProtocol6WithError(provider.NewWithClient("test", c)()),
	}
}

func userConfig(email string, roles ...string) string {
	quoted := make([]string, len(roles))
	for i, r := range roles {
		quoted[i] = fmt.Sprintf("%q", r)
	}
	return fmt.Sprintf(`
resource "quality_user" "test" {
  email = %q
  roles = [%s]
}
`, email, strings.Join(quoted, ", "))
}

func importBlock(email string) string {
	return fmt.Sprintf(`
import {
  to = quality_user.test
  id = %q
}
`, email)
}

// checkFakeRoles checks the roles of the member with the email in the fake.
func checkFakeRoles(fake *fakeapi.Server, email string, want ...usersv1.UserRole) resource.TestCheckFunc {
	return func(*terraform.State) error {
		u, ok := fake.User(email)
		if !ok {
			return fmt.Errorf("the fake has no user %q", email)
		}
		if fmt.Sprint(u.Roles) != fmt.Sprint(want) {
			return fmt.Errorf("roles of %q = %v, want %v", email, u.Roles, want)
		}
		return nil
	}
}

func checkNotMember(fake *fakeapi.Server, email string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		if u, ok := fake.User(email); ok && len(u.Roles) > 0 {
			return fmt.Errorf("%q is still a member with the roles %v", email, u.Roles)
		}
		return nil
	}
}

func TestUserResourceCRUD(t *testing.T) {
	fake, factories := startUserFake(t)
	const email = "alice@example.com"
	var createdID string

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		CheckDestroy:             checkNotMember(fake, email),
		Steps: []resource.TestStep{
			{
				Config: userConfig(email, "USER_ROLE_ANALYST"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(userAddr, "email", email),
					resource.TestCheckResourceAttr(userAddr, "roles.#", "1"),
					resource.TestCheckTypeSetElemAttr(userAddr, "roles.*", "USER_ROLE_ANALYST"),
					resource.TestCheckResourceAttr(userAddr, "status", "USER_STATUS_SETUP_PENDING"),
					resource.TestCheckResourceAttr(userAddr, "first_name", ""),
					resource.TestCheckResourceAttrWith(userAddr, "id", func(v string) error {
						u, _ := fake.User(email)
						if v == "" || v != u.GetId() {
							return fmt.Errorf("id = %q, want the id of the fake user %q", v, u.GetId())
						}
						createdID = v
						return nil
					}),
					checkFakeRoles(fake, email, usersv1.UserRole_USER_ROLE_ANALYST),
					func(*terraform.State) error {
						// The plan and the apply each run the plan check, then the create writes.
						reqs := fake.Requests(setRolesRPC)
						if len(reqs) < 2 {
							return fmt.Errorf("BatchSetUserRoles calls = %d, want the plan check and the create", len(reqs))
						}
						for i, r := range reqs {
							dry := r.(*usersv1.BatchSetUserRolesRequest).DryRun
							if dry != (i < len(reqs)-1) {
								return fmt.Errorf("request %d of %d has dry_run = %v", i+1, len(reqs), dry)
							}
						}
						real := reqs[len(reqs)-1].(*usersv1.BatchSetUserRolesRequest)
						if id := real.Users[0].Identity; id != "email:"+email {
							return fmt.Errorf("create identity = %q", id)
						}
						return nil
					},
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				Config: userConfig(email, "USER_ROLE_DEVELOPER", "USER_ROLE_ANALYST"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(userAddr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(userAddr, "roles.#", "2"),
					resource.TestCheckResourceAttrWith(userAddr, "id", func(v string) error {
						if v != createdID {
							return fmt.Errorf("id changed from %q to %q", createdID, v)
						}
						return nil
					}),
					checkFakeRoles(fake, email, usersv1.UserRole_USER_ROLE_DEVELOPER, usersv1.UserRole_USER_ROLE_ANALYST),
					func(*terraform.State) error {
						reqs := fake.Requests(setRolesRPC)
						last := reqs[len(reqs)-1].(*usersv1.BatchSetUserRolesRequest)
						if want := "synq:" + createdID; last.Users[0].Identity != want {
							return fmt.Errorf("update identity = %q, want %q", last.Users[0].Identity, want)
						}
						return nil
					},
				),
			},
			{
				// The letter case of the email does not replace the user.
				Config: userConfig("Alice@example.com", "USER_ROLE_DEVELOPER", "USER_ROLE_ANALYST"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(userAddr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.TestCheckResourceAttr(userAddr, "email", "Alice@example.com"),
			},
			{
				ResourceName:                         userAddr,
				ImportState:                          true,
				ImportStateId:                        "Alice@example.com",
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "email",
			},
		},
	})
	if n := len(fake.Requests(removeRPC)); n != 2 {
		t.Errorf("RemoveUserRole calls = %d, want one for each role", n)
	}
}

func TestUserResourceImportByEmail(t *testing.T) {
	fake, factories := startUserFake(t)
	fake.PutUser(&usersv1.User{
		Id: "bob-id", Email: "bob@example.com", FirstName: "Bob", LastName: "Builder",
		Roles:  []usersv1.UserRole{usersv1.UserRole_USER_ROLE_BUSINESS_USER},
		Status: usersv1.UserStatus_USER_STATUS_ACTIVE,
	})
	cfg := userConfig("bob@example.com", "USER_ROLE_BUSINESS_USER")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		CheckDestroy:             checkNotMember(fake, "bob@example.com"),
		Steps: []resource.TestStep{
			{
				// An import step cannot be the first step with OpenTofu, so
				// the first step uses an import block.
				Config: importBlock("bob@example.com") + cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(userAddr, plancheck.ResourceActionNoop)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(userAddr, "id", "bob-id"),
					resource.TestCheckResourceAttr(userAddr, "email", "bob@example.com"),
					resource.TestCheckResourceAttr(userAddr, "first_name", "Bob"),
					resource.TestCheckResourceAttr(userAddr, "last_name", "Builder"),
					resource.TestCheckResourceAttr(userAddr, "status", "USER_STATUS_ACTIVE"),
					resource.TestCheckResourceAttr(userAddr, "roles.#", "1"),
					resource.TestCheckTypeSetElemAttr(userAddr, "roles.*", "USER_ROLE_BUSINESS_USER"),
				),
			},
			{
				// The import writes nothing, and the next plan has no change.
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				Config:        cfg,
				ResourceName:  userAddr,
				ImportState:   true,
				ImportStateId: "bob-id",
				ExpectError:   regexp.MustCompile(`is not an email`),
			},
		},
	})
	if n := len(fake.Requests(setRolesRPC)); n != 0 {
		t.Errorf("BatchSetUserRoles calls = %d, want 0", n)
	}
}

func TestUserResourcePlanCheckError(t *testing.T) {
	fake, factories := startUserFake(t)
	st, err := status.New(codes.InvalidArgument, "invalid request").WithDetails(&errdetails.BadRequest{
		FieldViolations: []*errdetails.BadRequest_FieldViolation{{Field: "users[0].roles[0]", Description: "the role is not allowed"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	fake.FailNext(setRolesRPC, st.Err())

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config:      userConfig("carol@example.com", "USER_ROLE_ANALYST"),
			ExpectError: regexp.MustCompile(`(?s)the role is not\s+allowed.*INVALID_ARGUMENT`),
		}},
	})
	reqs := fake.Requests(setRolesRPC)
	if len(reqs) != 1 || !reqs[0].(*usersv1.BatchSetUserRolesRequest).DryRun {
		t.Fatalf("BatchSetUserRoles requests = %v, want one dry run", reqs)
	}
	if _, ok := fake.User("carol@example.com"); ok {
		t.Fatal("the plan check wrote the user")
	}
}

func TestUserResourceRefusesExistingMember(t *testing.T) {
	fake, factories := startUserFake(t)
	fake.PutUser(&usersv1.User{Email: "frank@example.com", Roles: []usersv1.UserRole{usersv1.UserRole_USER_ROLE_DEVELOPER}})
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config:      userConfig("frank@example.com", "USER_ROLE_ANALYST"),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`(?s)already a member.*tofu\s+import`),
		}},
	})
}

func TestUserResourceUnknownRole(t *testing.T) {
	fake, factories := startUserFake(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config:      userConfig("dave@example.com", "USER_ROLE_ASTRONAUT"),
			ExpectError: regexp.MustCompile(`does not know the role "USER_ROLE_ASTRONAUT"`),
		}},
	})
	if n := len(fake.Requests(setRolesRPC)); n != 0 {
		t.Errorf("BatchSetUserRoles calls = %d, want 0", n)
	}
}

func TestUserResourceCallerOwnRoles(t *testing.T) {
	_, factories := startUserFake(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: importBlock("admin@example.com") + userConfig("admin@example.com", "USER_ROLE_ADMIN"),
			},
			{
				Config:      userConfig("admin@example.com", "USER_ROLE_ANALYST"),
				ExpectError: regexp.MustCompile(`(?s)PERMISSION_DENIED.*caller\s+cannot\s+change\s+its\s+own\s+roles`),
			},
			{
				// Remove the caller from the state, so that the destroy does
				// not remove its roles.
				Config: `removed {
  from = quality_user.test
  lifecycle {
    destroy = false
  }
}`,
			},
		},
	})
}

func TestUserResourceRemovedOutside(t *testing.T) {
	fake, factories := startUserFake(t)
	const email = "erin@example.com"
	cfg := userConfig(email, "USER_ROLE_ANALYST")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				PreConfig: func() {
					// A person removes the user in the app.
					u, _ := fake.User(email)
					u.Roles = nil
					fake.PutUser(u)
				},
				Config:             cfg,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

// TestAccUser runs against a real workspace. It needs TF_ACC=1,
// QUALITY_CLIENT_ID, QUALITY_CLIENT_SECRET and QUALITY_API_ENDPOINT or
// QUALITY_REGION. The API client must be an Admin of the workspace.
func TestAccUser(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("set TF_ACC=1 to run the acceptance tests")
	}
	userTestBinary(t)
	email := fmt.Sprintf("tf-acc-%s@example.com", acctest.RandString(10))
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"quality": providerserver.NewProtocol6WithError(provider.New("test")()),
		},
		CheckDestroy: func(*terraform.State) error {
			c, err := client.New(context.Background(), client.Config{
				ClientID:     os.Getenv("QUALITY_CLIENT_ID"),
				ClientSecret: os.Getenv("QUALITY_CLIENT_SECRET"),
				Endpoint:     os.Getenv("QUALITY_API_ENDPOINT"),
				Region:       os.Getenv("QUALITY_REGION"),
			})
			if err != nil {
				return err
			}
			defer func() { _ = c.Close() }()
			res, err := c.Users().GetByEmail(context.Background(), &usersv1.GetByEmailRequest{Email: email})
			if err != nil {
				return err
			}
			if res.GetUser() != nil {
				return fmt.Errorf("%q is still a member", email)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: userConfig(email, "USER_ROLE_BUSINESS_USER"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(userAddr, "id"),
					resource.TestCheckResourceAttrSet(userAddr, "status"),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				Config: userConfig(email, "USER_ROLE_BUSINESS_USER", "USER_ROLE_ANALYST"),
				Check:  resource.TestCheckResourceAttr(userAddr, "roles.#", "2"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				ResourceName:                         userAddr,
				ImportState:                          true,
				ImportStateId:                        email,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "email",
				// The status can move from USER_STATUS_SETUP_PENDING between the reads.
				ImportStateVerifyIgnore: []string{"status"},
			},
		},
	})
}
