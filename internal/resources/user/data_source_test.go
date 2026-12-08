package user_test

import (
	"regexp"
	"testing"
	"time"

	usersv1 "buf.build/gen/go/getsynq/api/protocolbuffers/go/synq/users/v1"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/getsynq/terraform-provider-quality/internal/acctest"
	"github.com/getsynq/terraform-provider-quality/internal/fakeapi"
)

const getByEmail = "/synq.users.v1.UsersService/GetByEmail"

func TestMain(m *testing.M) { acctest.Main(m) }

const aliceConfig = `
data "quality_user" "alice" {
  email = "alice@example.com"
}
`

func TestUserDataSource(t *testing.T) {
	fake, c := fakeapi.Start(t)
	fake.PutUser(&usersv1.User{
		Id:        "6f1c2a52-6d43-4d55-9d3b-5e0f6c1d2e3f",
		Email:     "alice@example.com",
		FirstName: "Alice",
		LastName:  "Doe",
		Roles:     []usersv1.UserRole{usersv1.UserRole_USER_ROLE_DEVELOPER, usersv1.UserRole_USER_ROLE_ADMIN},
		Status:    usersv1.UserStatus_USER_STATUS_ACTIVE,
		CreatedAt: timestamppb.New(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)),
	})
	// A user with no role is not a member of the workspace.
	fake.PutUser(&usersv1.User{Email: "bob@example.com"})

	const name = "data.quality_user.alice"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{
			{
				Config: aliceConfig,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", "6f1c2a52-6d43-4d55-9d3b-5e0f6c1d2e3f"),
					resource.TestCheckResourceAttr(name, "email", "alice@example.com"),
					resource.TestCheckResourceAttr(name, "first_name", "Alice"),
					resource.TestCheckResourceAttr(name, "last_name", "Doe"),
					resource.TestCheckResourceAttr(name, "status", "USER_STATUS_ACTIVE"),
					resource.TestCheckResourceAttr(name, "created_at", "2026-01-02T03:04:05Z"),
					resource.TestCheckResourceAttr(name, "roles.#", "2"),
					resource.TestCheckTypeSetElemAttr(name, "roles.*", "USER_ROLE_ADMIN"),
					resource.TestCheckTypeSetElemAttr(name, "roles.*", "USER_ROLE_DEVELOPER"),
					resource.TestCheckResourceAttr(name, "identities.#", "2"),
					resource.TestCheckResourceAttr(name, "identities.0", "synq:6f1c2a52-6d43-4d55-9d3b-5e0f6c1d2e3f"),
					resource.TestCheckResourceAttr(name, "identities.1", "email:alice@example.com"),
				),
			},
			{
				Config: `
data "quality_user" "bob" {
  email = "bob@example.com"
}
`,
				ExpectError: regexp.MustCompile(`no member with the email\s+"bob@example.com"`),
			},
		},
	})

	reqs := fake.Requests(getByEmail)
	if len(reqs) == 0 {
		t.Fatal("the data source sent no GetByEmail")
	}
	if got := reqs[0].(interface{ GetEmail() string }).GetEmail(); got != "alice@example.com" {
		t.Errorf("GetByEmail email = %q, want alice@example.com", got)
	}
}

func TestUserDataSourceNotFound(t *testing.T) {
	_, c := fakeapi.Start(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{{
			Config:      aliceConfig,
			ExpectError: regexp.MustCompile(`no member with the email\s+"alice@example.com"`),
		}},
	})
}

func TestUserDataSourceAPIError(t *testing.T) {
	fake, c := fakeapi.Start(t)
	fake.PutUser(&usersv1.User{Email: "alice@example.com", Roles: []usersv1.UserRole{usersv1.UserRole_USER_ROLE_ANALYST}})
	// The test framework can read the data source more than once.
	for range 3 {
		fake.FailNext(getByEmail, status.Error(codes.PermissionDenied, "missing scope"))
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.Factories(c),
		Steps: []resource.TestStep{{
			Config:      aliceConfig,
			ExpectError: regexp.MustCompile(`(?s)Cannot read the user.*PERMISSION_DENIED: missing scope`),
		}},
	})
}

// TestAccUserDataSource reads a real member. It needs TF_ACC=1, the
// credentials of a test workspace and QUALITY_TEST_USER_EMAIL.
func TestAccUserDataSource(t *testing.T) {
	email := acctest.PreCheckAcc(t, "QUALITY_TEST_USER_EMAIL")[0]
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acctest.AccFactories(),
		Steps: []resource.TestStep{{
			Config: `
data "quality_user" "test" {
  email = "` + email + `"
}
`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrSet("data.quality_user.test", "id"),
				resource.TestCheckResourceAttrSet("data.quality_user.test", "status"),
			),
		}},
	})
}
