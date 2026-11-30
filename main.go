// SPDX-License-Identifier: MPL-2.0

// Command terraform-provider-rustrak serves the Rustrak provider to OpenTofu
// and Terraform.
package main

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"github.com/janatjak/terraform-provider-rustrak/internal/provider"
)

// version is set by GoReleaser.
var version = "dev"

func main() {
	var debug bool
	flag.BoolVar(&debug, "debug", false, "run the provider with support for debuggers like delve")
	flag.Parse()

	opts := providerserver.ServeOpts{
		// OpenTofu resolves the short source address janatjak/rustrak to this
		// registry. When debugging with Terraform, reattach with
		// registry.terraform.io/janatjak/rustrak instead.
		Address: "registry.opentofu.org/janatjak/rustrak",
		Debug:   debug,
	}

	if err := providerserver.Serve(context.Background(), provider.New(version), opts); err != nil {
		log.Fatal(err.Error())
	}
}
