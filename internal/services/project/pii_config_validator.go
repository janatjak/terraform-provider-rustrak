// SPDX-License-Identifier: MPL-2.0

package project

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// piiConfigKeys are the top-level keys of Sentry's relayPiiConfig. Rustrak
// does not use vars, but rules copied from Sentry may carry it.
var piiConfigKeys = []string{"applications", "rules", "vars"}

// piiConfigValidator reports the mistakes in relay_pii_config that Rustrak
// accepts without a word, leaving personal data unfiltered: it ignores keys
// it does not know and skips rules that do not exist. The mistakes Rustrak
// refuses, such as a bad selector, are left to its 400.
type piiConfigValidator struct{}

func (v piiConfigValidator) Description(_ context.Context) string {
	return "must have no top-level keys other than " + strings.Join(piiConfigKeys, ", ")
}

func (v piiConfigValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v piiConfigValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	// Text that is not JSON is reported by the attribute's type.
	var config map[string]json.RawMessage
	if err := json.Unmarshal([]byte(req.ConfigValue.ValueString()), &config); err != nil {
		return
	}

	for _, key := range slices.Sorted(maps.Keys(config)) {
		if !slices.Contains(piiConfigKeys, key) {
			resp.Diagnostics.AddAttributeError(req.Path, "Unknown key in the data scrubbing rules",
				fmt.Sprintf("The value %s, got %q: Rustrak would ignore it and filter nothing by it.", v.Description(ctx), key))
		}
	}

	for _, name := range undefinedRules(config) {
		resp.Diagnostics.AddAttributeWarning(req.Path, "Undefined data scrubbing rule",
			fmt.Sprintf("The rule %q is used but not defined in rules, and it is not a built-in one, whose names "+
				"start with @. Rustrak skips it without an error, so it filters nothing.", name))
	}
}

// piiRule is the part of a rule that names other rules.
type piiRule struct {
	Type  string   `json:"type"`
	Rules []string `json:"rules"`
	Rule  string   `json:"rule"`
}

// references are the rules this one stands for.
func (r piiRule) references() []string {
	switch r.Type {
	case "multiple":
		return r.Rules
	case "alias":
		return []string{r.Rule}
	default:
		return nil
	}
}

// undefinedRules are the names config uses, in applications or in other
// rules, that are neither defined in it nor built in. It finds none in a
// config of another shape, which Rustrak refuses.
func undefinedRules(config map[string]json.RawMessage) []string {
	var applications map[string][]string
	if !decodeOptional(config["applications"], &applications) {
		return nil
	}

	var rules map[string]piiRule
	if !decodeOptional(config["rules"], &rules) {
		return nil
	}

	var used []string
	for _, names := range applications {
		used = append(used, names...)
	}

	for _, rule := range rules {
		used = append(used, rule.references()...)
	}

	undefined := slices.DeleteFunc(used, func(name string) bool {
		_, defined := rules[name]

		return defined || strings.HasPrefix(name, "@")
	})
	slices.Sort(undefined)

	return slices.Compact(undefined)
}

// decodeOptional decodes raw into target and reports whether it could; a
// missing value leaves target as it is.
func decodeOptional(raw json.RawMessage, target any) bool {
	return raw == nil || json.Unmarshal(raw, target) == nil
}
