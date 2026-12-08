// Package acctest holds the test setup that the tests of each resource and
// data source share: the provider factories and the OpenTofu binary.
package acctest

import (
	"os"
	"os/exec"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"

	"github.com/getsynq/terraform-provider-quality/internal/client"
	"github.com/getsynq/terraform-provider-quality/internal/provider"
)

// Main runs the tests of a package. Call it from TestMain.
//
// If Terraform is not installed and TF_ACC_TERRAFORM_PATH is not set, the
// tests use the OpenTofu binary on PATH. OpenTofu refuses the default
// provider namespace of terraform-plugin-testing, so Main sets
// TF_ACC_PROVIDER_NAMESPACE if it is not set.
func Main(m *testing.M) {
	if os.Getenv("TF_ACC_TERRAFORM_PATH") == "" {
		if _, err := exec.LookPath("terraform"); err != nil {
			if tofu, err := exec.LookPath("tofu"); err == nil {
				_ = os.Setenv("TF_ACC_TERRAFORM_PATH", tofu)
			}
		}
	}
	if os.Getenv("TF_ACC_PROVIDER_NAMESPACE") == "" {
		_ = os.Setenv("TF_ACC_PROVIDER_NAMESPACE", "getsynq")
	}
	os.Exit(m.Run())
}

// Factories returns the provider factories for a unit test. The provider uses
// c, for example the client of fakeapi.Start.
func Factories(c *client.Client) map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"quality": providerserver.NewProtocol6WithError(provider.NewWithClient("test", c)()),
	}
}

// AccFactories returns the provider factories for an acceptance test. The
// provider reads its target and credentials from the environment.
func AccFactories() map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"quality": providerserver.NewProtocol6WithError(provider.New("test")()),
	}
}

// PreCheckAcc skips t if TF_ACC is not set, or if one of the environment
// variables in env is not set. It returns the values of env.
func PreCheckAcc(t *testing.T, env ...string) []string {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC is not set")
	}
	out := make([]string, len(env))
	for i, name := range env {
		out[i] = os.Getenv(name)
		if out[i] == "" {
			t.Skip(name + " is not set")
		}
	}
	return out
}
