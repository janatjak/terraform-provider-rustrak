// SPDX-License-Identifier: MPL-2.0

// Package acctest holds helpers for acceptance tests.
//
// Acceptance tests run against a real Rustrak instance (see
// docker-compose.test.yml and `make testacc`). OpenTofu is the primary
// target: set TF_ACC_TERRAFORM_PATH to the tofu binary,
// TF_ACC_PROVIDER_HOST=registry.opentofu.org and
// TF_ACC_PROVIDER_NAMESPACE=janatjak.
package acctest

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	goversion "github.com/hashicorp/go-version"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	sdkacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"

	"github.com/janatjak/terraform-provider-rustrak/internal/client"
	"github.com/janatjak/terraform-provider-rustrak/internal/provider"
)

// ResourcePrefix starts the name of every object an acceptance test creates.
const ResourcePrefix = "tf-acc-"

// ProtoV6ProviderFactories serves the provider in-process to the test runner.
var ProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"rustrak": providerserver.NewProtocol6WithError(provider.New("test")()),
}

// EnvAllowRemote must be "1" to run acceptance tests against an instance
// that is not on localhost. The tests create and delete objects and rewrite
// instance-wide settings such as retention, so they must not reach a real
// instance by accident (for example through a RUSTRAK_ENDPOINT exported in
// the shell).
const EnvAllowRemote = "RUSTRAK_ACC_ALLOW_REMOTE"

// PreCheck fails the test early when the instance under test is not
// configured or is not a local, disposable one.
func PreCheck(t *testing.T) {
	t.Helper()

	for _, env := range []string{provider.EnvEndpoint, provider.EnvToken} {
		if os.Getenv(env) == "" {
			t.Fatalf("%s must be set for acceptance tests (see `make rustrak-up`)", env)
		}
	}

	endpoint := os.Getenv(provider.EnvEndpoint)
	if !isLocal(endpoint) && os.Getenv(EnvAllowRemote) != "1" {
		t.Fatalf("refusing to run acceptance tests against %s: they create and delete objects and change "+
			"instance-wide settings. Use the container from `make rustrak-up`, or set %s=1 for a disposable remote instance.",
			endpoint, EnvAllowRemote)
	}
}

func isLocal(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil {
		return false
	}

	switch u.Hostname() {
	case "localhost", "127.0.0.1", "::1":
		return true
	}

	return false
}

// TestCase returns an acceptance test case against the instance under test,
// skipped on OpenTofu and Terraform versions the provider does not support.
func TestCase(t *testing.T, steps ...resource.TestStep) resource.TestCase {
	t.Helper()

	return resource.TestCase{
		PreCheck:                 func() { PreCheck(t) },
		ProtoV6ProviderFactories: ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{MinimumCoreVersion()},
		Steps:                    steps,
	}
}

// RandomName returns a unique name for a test object, starting with
// ResourcePrefix. It is also a valid slug.
func RandomName() string {
	return ResourcePrefix + sdkacctest.RandStringFromCharSet(10, sdkacctest.CharSetAlphaNum)
}

// Client returns an API client for the instance under test, for checks and
// out-of-band changes that bypass the provider.
func Client(t *testing.T) *client.Client {
	t.Helper()

	c, err := client.New(client.Config{
		Endpoint: os.Getenv(provider.EnvEndpoint),
		Token:    os.Getenv(provider.EnvToken),
	})
	if err != nil {
		t.Fatalf("creating API client: %s", err)
	}

	return c
}

// ErrorPattern matches message in CLI output. OpenTofu and Terraform wrap long
// diagnostics, so any run of whitespace in message matches any whitespace,
// line breaks included.
func ErrorPattern(message string) *regexp.Regexp {
	words := strings.Fields(message)
	for i, word := range words {
		words[i] = regexp.QuoteMeta(word)
	}

	return regexp.MustCompile(strings.Join(words, `\s+`))
}

// UsingOpenTofu reports whether the tests run with the tofu binary.
func UsingOpenTofu() bool {
	return strings.HasPrefix(filepath.Base(os.Getenv("TF_ACC_TERRAFORM_PATH")), "tofu")
}

// SkipBelow skips a test on OpenTofu older than tofu or Terraform older than
// terraform. An empty string means the feature is unavailable on that
// product, so the test is always skipped there.
//
// Use it instead of tfversion.SkipBelow: `tofu version -json` reports
// OpenTofu's own version in the terraform_version field, so the stock checks
// would compare OpenTofu versions against Terraform version numbers.
func SkipBelow(tofu, terraform string) tfversion.TerraformVersionCheck {
	return coreVersionCheck{tofu: tofu, terraform: terraform}
}

// MinimumCoreVersion skips tests on versions older than the provider supports.
func MinimumCoreVersion() tfversion.TerraformVersionCheck {
	return SkipBelow("1.12.0", "1.12.0")
}

type coreVersionCheck struct {
	tofu      string
	terraform string
}

func (c coreVersionCheck) CheckTerraformVersion(_ context.Context, req tfversion.CheckTerraformVersionRequest, resp *tfversion.CheckTerraformVersionResponse) {
	product, minimum := "Terraform", c.terraform
	if UsingOpenTofu() {
		product, minimum = "OpenTofu", c.tofu
	}

	if minimum == "" {
		resp.Skip = fmt.Sprintf("not supported on %s", product)
		return
	}

	if req.TerraformVersion == nil {
		return
	}

	if req.TerraformVersion.LessThan(goversion.Must(goversion.NewVersion(minimum))) {
		resp.Skip = fmt.Sprintf("requires %s %s or later, running %s", product, minimum, req.TerraformVersion)
	}
}
