package domainmember_test

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"testing"

	"buf.build/gen/go/getsynq/api/grpc/go/synq/domains/members/v1/membersv1grpc"
	membersv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/domains/members/v1"
	domainsv2 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/domains/v2"
	sdkacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/getsynq/terraform-provider-quality/internal/acctest"
	"github.com/getsynq/terraform-provider-quality/internal/client"
	"github.com/getsynq/terraform-provider-quality/internal/fakeapi"
)

func TestMain(m *testing.M) { acctest.Main(m) }

const (
	memberAddr = "quality_domain_member.test"
	domainID   = "8f0c3a52-6a1e-4c55-9d0e-2f4b1c7a9e01"
	aliceID    = "1b9d6bcd-bbfd-4b2d-9b5d-ab8dfbbd4bed"
	bobID      = "6ec0bd7f-11c0-43da-975e-2a8ad9ebae0b"
	addRPC     = membersv1grpc.DomainMembersService_AddDomainMembers_FullMethodName
	removeRPC  = membersv1grpc.DomainMembersService_RemoveDomainMembers_FullMethodName
	listRPC    = membersv1grpc.DomainMembersService_ListDomainMembers_FullMethodName
)

func startFake(t *testing.T) (*fakeapi.Server, *client.Client) {
	t.Helper()
	fake, c := fakeapi.Start(t)
	fake.PutDomain(&domainsv2.Domain{Id: domainID, Name: "finance"})
	return fake, c
}

func memberConfig(domain, user string) string {
	return fmt.Sprintf(`
resource "quality_domain_member" "test" {
  domain_id = %q
  user_id   = %q
}
`, domain, user)
}

func importBlock(id string) string {
	return fmt.Sprintf(`
import {
  to = quality_domain_member.test
  id = %q
}
`, id)
}

func checkMembers(fake *fakeapi.Server, want ...string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		got := fake.DomainMembers(domainID)
		if !slices.Equal(got, want) {
			return fmt.Errorf("members of the domain = %v, want %v", got, want)
		}
		return nil
	}
}

func addMember(t *testing.T, c *client.Client, user string) {
	t.Helper()
	_, err := c.DomainMembers().AddDomainMembers(context.Background(),
		&membersv1.AddDomainMembersRequest{DomainId: domainID, UserIds: []string{user}})
	if err != nil {
		t.Fatal(err)
	}
}

func TestDomainMemberCRUD(t *testing.T) {
	fake, c := startFake(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		CheckDestroy:             checkMembers(fake),
		Steps: []resource.TestStep{
			{
				Config: memberConfig(domainID, aliceID),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(memberAddr, "id", domainID+"/"+aliceID),
					resource.TestCheckResourceAttr(memberAddr, "domain_id", domainID),
					resource.TestCheckResourceAttr(memberAddr, "user_id", aliceID),
					checkMembers(fake, aliceID),
				),
			},
			{
				// A change of the user replaces the pair.
				Config: memberConfig(domainID, bobID),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(memberAddr, plancheck.ResourceActionDestroyBeforeCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(memberAddr, "id", domainID+"/"+bobID),
					checkMembers(fake, bobID),
				),
			},
			{
				ResourceName:      memberAddr,
				ImportState:       true,
				ImportStateId:     domainID + "/" + bobID,
				ImportStateVerify: true,
			},
		},
	})
	for _, rpc := range []string{addRPC, removeRPC} {
		for _, r := range fake.Requests(rpc) {
			var ids []string
			switch m := r.(type) {
			case *membersv1.AddDomainMembersRequest:
				ids = m.UserIds
			case *membersv1.RemoveDomainMembersRequest:
				ids = m.UserIds
			}
			if len(ids) != 1 {
				t.Errorf("%s sent %d user ids, want 1", rpc, len(ids))
			}
		}
	}
	if n := len(fake.Requests(addRPC)); n != 2 {
		t.Errorf("AddDomainMembers calls = %d, want 2", n)
	}
	if n := len(fake.Requests(removeRPC)); n != 2 {
		t.Errorf("RemoveDomainMembers calls = %d, want 2", n)
	}
}

func TestDomainMemberImport(t *testing.T) {
	fake, c := startFake(t)
	addMember(t, c, aliceID)
	cfg := memberConfig(domainID, aliceID)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		CheckDestroy:             checkMembers(fake),
		Steps: []resource.TestStep{
			{
				Config: importBlock(domainID+"/"+aliceID) + cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(memberAddr, plancheck.ResourceActionNoop)},
				},
				Check: resource.TestCheckResourceAttr(memberAddr, "id", domainID+"/"+aliceID),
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
				ResourceName:  memberAddr,
				ImportState:   true,
				ImportStateId: aliceID,
				ExpectError:   regexp.MustCompile(`is not in the form`),
			},
		},
	})
	if n := len(fake.Requests(addRPC)); n != 1 {
		t.Errorf("AddDomainMembers calls = %d, want only the setup call", n)
	}
}

func TestDomainMemberImportMissingPair(t *testing.T) {
	_, c := startFake(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{{
			Config:      importBlock(domainID+"/"+aliceID) + memberConfig(domainID, aliceID),
			ExpectError: regexp.MustCompile(`(?i)cannot import non-existent remote object`),
		}},
	})
}

func TestDomainMemberRefusesExistingPair(t *testing.T) {
	fake, c := startFake(t)
	addMember(t, c, aliceID)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{{
			Config:      memberConfig(domainID, aliceID),
			ExpectError: regexp.MustCompile(`(?s)already a member of the domain.*tofu\s+import`),
		}},
	})
	if got := fake.DomainMembers(domainID); !slices.Equal(got, []string{aliceID}) {
		t.Errorf("members = %v, the failed create must keep the pair", got)
	}
}

func TestDomainMemberRemovedOutside(t *testing.T) {
	fake, c := startFake(t)
	cfg := memberConfig(domainID, aliceID)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				PreConfig: func() {
					// A person removes the member in the app.
					_, err := c.DomainMembers().RemoveDomainMembers(context.Background(),
						&membersv1.RemoveDomainMembersRequest{DomainId: domainID, UserIds: []string{aliceID}})
					if err != nil {
						t.Fatal(err)
					}
				},
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(memberAddr, plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: checkMembers(fake, aliceID),
			},
		},
	})
}

func TestDomainMemberDomainGone(t *testing.T) {
	_, c := startFake(t)
	cfg := memberConfig(domainID, aliceID)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				// A person deletes the domain in the app. The read removes the
				// pair from the state, and the destroy at the end succeeds.
				PreConfig: func() {
					if _, err := c.Domains().Delete(context.Background(), &domainsv2.DeleteRequest{Id: domainID}); err != nil {
						t.Fatal(err)
					}
				},
				Config:             cfg,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestDomainMemberDeleteOfMissingPair(t *testing.T) {
	fake, c := startFake(t)
	cfg := memberConfig(domainID, aliceID)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				// The server says NOT_FOUND for the remove of a pair that is
				// gone. The destroy succeeds.
				PreConfig: func() {
					fake.FailNext(removeRPC, status.Error(codes.NotFound, "the member is not found"))
				},
				Config:  cfg,
				Destroy: true,
			},
		},
	})
	// The fake failed the remove, so it still has the pair.
	if got := fake.DomainMembers(domainID); !slices.Equal(got, []string{aliceID}) {
		t.Errorf("members = %v, want the NOT_FOUND remove to change nothing", got)
	}
}

func TestDomainMemberAddError(t *testing.T) {
	fake, c := startFake(t)
	st, err := status.New(codes.InvalidArgument, "invalid request").WithDetails(&errdetails.BadRequest{
		FieldViolations: []*errdetails.BadRequest_FieldViolation{{Field: "user_ids[0]", Description: "the user is not a member of the workspace"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	fake.FailNext(addRPC, st.Err())
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{{
			Config:      memberConfig(domainID, aliceID),
			ExpectError: regexp.MustCompile(`(?s)user_id.*the user is not\s+a member of the workspace.*INVALID_ARGUMENT`),
		}},
	})
	if got := fake.DomainMembers(domainID); len(got) != 0 {
		t.Errorf("members = %v, want none", got)
	}
}

func TestDomainMemberReadError(t *testing.T) {
	fake, c := startFake(t)
	cfg := memberConfig(domainID, aliceID)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				PreConfig: func() {
					fake.FailNext(listRPC, status.Error(codes.PermissionDenied, "missing scope"))
				},
				Config:      cfg,
				ExpectError: regexp.MustCompile(`(?s)Cannot read the domain member.*PERMISSION_DENIED`),
			},
		},
	})
}

// TestAccDomainMember adds a real user to a domain that the test creates. It
// needs TF_ACC=1, the credentials of a test workspace and QUALITY_TEST_USER_EMAIL.
func TestAccDomainMember(t *testing.T) {
	env := acctest.PreCheckAcc(t, "QUALITY_TEST_USER_EMAIL")
	email := env[0]
	cfg := fmt.Sprintf(`
data "quality_user" "test" {
  email = %q
}

resource "quality_domain" "test" {
  name = %q
}

resource "quality_domain_member" "test" {
  domain_id = quality_domain.test.id
  user_id   = data.quality_user.test.id
}
`, email, "tf-acc-"+sdkacctest.RandString(10))
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.AccFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair(memberAddr, "domain_id", "quality_domain.test", "id"),
					resource.TestCheckResourceAttrPair(memberAddr, "user_id", "data.quality_user.test", "id"),
				),
			},
			{
				ResourceName:      memberAddr,
				ImportState:       true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) { return s.RootModule().Resources[memberAddr].Primary.ID, nil },
				ImportStateVerify: true,
			},
		},
	})
}
