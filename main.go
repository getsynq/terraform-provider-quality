// Command terraform-provider-quality is the OpenTofu and Terraform provider
// for Coalesce Quality.
package main

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"github.com/getsynq/terraform-provider-quality/internal/provider"
)

// version is set by GoReleaser.
var version = "dev"

// Address is the registry address of the provider.
const Address = "registry.terraform.io/getsynq/quality"

func main() {
	var debug bool
	flag.BoolVar(&debug, "debug", false, "Start the provider with support for debuggers such as delve.")
	flag.Parse()

	err := providerserver.Serve(context.Background(), provider.New(version), providerserver.ServeOpts{
		Address: Address,
		Debug:   debug,
	})
	if err != nil {
		log.Fatal(err.Error())
	}
}
