// SPDX-License-Identifier: MPL-2.0

// Package uptimemonitor implements the rustrak_uptime_monitor resource.
package uptimemonitor

import (
	"context"
	"encoding/json"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/oapi-codegen/nullable"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
	"github.com/janatjak/terraform-provider-rustrak/internal/services/common"
)

// resourceModel is the state of a rustrak_uptime_monitor resource. HeadersWO
// is write-only: it is only ever set in the configuration.
type resourceModel struct {
	ID                types.String   `tfsdk:"id"`
	ProjectID         types.Int64    `tfsdk:"project_id"`
	Name              types.String   `tfsdk:"name"`
	Environment       types.String   `tfsdk:"environment"`
	URL               types.String   `tfsdk:"url"`
	Method            types.String   `tfsdk:"method"`
	Body              types.String   `tfsdk:"body"`
	IntervalSeconds   types.Int64    `tfsdk:"interval_seconds"`
	TimeoutMS         types.Int64    `tfsdk:"timeout_ms"`
	DowntimeThreshold types.Int64    `tfsdk:"downtime_threshold"`
	RecoveryThreshold types.Int64    `tfsdk:"recovery_threshold"`
	TraceSampling     types.Bool     `tfsdk:"trace_sampling"`
	Assertion         assertionValue `tfsdk:"assertion"`
	Enabled           types.Bool     `tfsdk:"enabled"`
	HeadersWO         types.Map      `tfsdk:"headers_wo"`
	HeadersWOVersion  types.Int64    `tfsdk:"headers_wo_version"`
}

// identityModel identifies a monitor for import blocks and resource identity.
type identityModel struct {
	ProjectID types.Int64  `tfsdk:"project_id"`
	ID        types.String `tfsdk:"id"`
}

// createRequest holds everything a new monitor needs, its headers included.
func createRequest(ctx context.Context, plan, config resourceModel) (rustrakapi.CreateUptimeMonitor, diag.Diagnostics) {
	check, diags := checkFromPlan(plan)

	headers, headerDiags := headersFromConfig(ctx, config)
	diags.Append(headerDiags...)

	check.Headers = nullable.NewNullableWithValue(headers)

	return rustrakapi.CreateUptimeMonitor{
		Name:        plan.Name.ValueString(),
		Environment: nullable.NewNullableWithValue(plan.Environment.ValueString()),
		Config:      check,
	}, diags
}

// updateRequest holds the full desired state of a monitor. Every field of
// the check is sent: Rustrak keeps the current value of one left out, so
// removing an attribute would otherwise not restore its default. The
// headers are sent only when withHeaders is set; left out, Rustrak keeps the
// stored ones.
func updateRequest(ctx context.Context, plan, config resourceModel, withHeaders bool) (rustrakapi.UpdateUptimeMonitor, diag.Diagnostics) {
	check, diags := checkFromPlan(plan)

	if withHeaders {
		headers, headerDiags := headersFromConfig(ctx, config)
		diags.Append(headerDiags...)

		check.Headers = nullable.NewNullableWithValue(headers)
	}

	return rustrakapi.UpdateUptimeMonitor{
		Name:        nullable.NewNullableWithValue(plan.Name.ValueString()),
		Environment: nullable.NewNullableWithValue(plan.Environment.ValueString()),
		Status:      nullable.NewNullableWithValue(statusFromEnabled(plan.Enabled.ValueBool())),
		Config:      nullable.NewNullableWithValue(check),
	}, diags
}

// disableRequest turns a monitor off and changes nothing else.
func disableRequest() rustrakapi.UpdateUptimeMonitor {
	return rustrakapi.UpdateUptimeMonitor{
		Status: nullable.NewNullableWithValue(rustrakapi.UptimeMonitorStatusDisabled),
	}
}

// checkFromPlan is the check without its headers. A null body is sent as
// "", which Rustrak stores as no body: null or a missing body would keep the
// one there was. A null assertion is sent as null for the same reason.
func checkFromPlan(plan resourceModel) (rustrakapi.UptimeConfigInput, diag.Diagnostics) {
	assertion, diags := assertionFromPlan(plan.Assertion)

	return rustrakapi.UptimeConfigInput{
		Assertion:         assertion,
		Url:               nullable.NewNullableWithValue(plan.URL.ValueString()),
		Method:            nullable.NewNullableWithValue(rustrakapi.UptimeMethod(plan.Method.ValueString())),
		Body:              nullable.NewNullableWithValue(plan.Body.ValueString()),
		IntervalSeconds:   nullable.NewNullableWithValue(int32(plan.IntervalSeconds.ValueInt64())),
		TimeoutMs:         nullable.NewNullableWithValue(int32(plan.TimeoutMS.ValueInt64())),
		DowntimeThreshold: nullable.NewNullableWithValue(int32(plan.DowntimeThreshold.ValueInt64())),
		RecoveryThreshold: nullable.NewNullableWithValue(int32(plan.RecoveryThreshold.ValueInt64())),
		TraceSampling:     nullable.NewNullableWithValue(plan.TraceSampling.ValueBool()),
	}, diags
}

// assertionFromPlan is the planned assertion, or an explicit null. It is
// validated again here: an assertion built from values unknown at plan time
// skipped the validator, and Rustrak would ignore a misspelt key.
func assertionFromPlan(value assertionValue) (nullable.Nullable[rustrakapi.Assertion], diag.Diagnostics) {
	var diags diag.Diagnostics

	if value.IsNull() {
		return nullable.NewNullNullable[rustrakapi.Assertion](), diags
	}

	if err := validateAssertion(value.ValueString()); err != nil {
		diags.AddAttributeError(path.Root("assertion"), "Invalid uptime assertion", err.Error())
		return nullable.NewNullNullable[rustrakapi.Assertion](), diags
	}

	var assertion rustrakapi.Assertion
	if err := json.Unmarshal([]byte(value.ValueString()), &assertion); err != nil {
		diags.AddAttributeError(path.Root("assertion"), "Invalid uptime assertion", err.Error())
	}

	return nullable.NewNullableWithValue(assertion), diags
}

// assertionFromAPI is the stored assertion as JSON text, or null.
func assertionFromAPI(stored nullable.Nullable[rustrakapi.Assertion]) (assertionValue, error) {
	assertion, err := stored.Get()
	if err != nil {
		return assertionNull(), nil //nolint:nilerr // Null or left out: no assertion.
	}

	text, err := json.Marshal(assertion)
	if err != nil {
		return assertionNull(), err
	}

	compact, err := compactAssertion(string(text))
	if err != nil {
		return assertionNull(), err
	}

	return assertionOf(compact), nil
}

// headersFromConfig turns the configured headers into Rustrak's [name,
// value] pairs, sorted by name so every request sends them in the same
// order. No headers configured gives an empty list, which removes them.
func headersFromConfig(ctx context.Context, config resourceModel) ([][]any, diag.Diagnostics) {
	headers := map[string]string{}

	if !config.HeadersWO.IsNull() && !config.HeadersWO.IsUnknown() {
		if diags := config.HeadersWO.ElementsAs(ctx, &headers, false); diags.HasError() {
			return nil, diags
		}
	}

	pairs := make([][]any, 0, len(headers))
	for _, name := range slices.Sorted(maps.Keys(headers)) {
		pairs = append(pairs, []any{name, headers[name]})
	}

	return pairs, nil
}

// sendHeaders reports whether an update sends the configured headers: when
// headers_wo_version changes, and when the URL moves to another origin,
// where Rustrak does not carry the stored values (they could otherwise be
// sent to a server whoever edits the monitor controls).
func sendHeaders(plan, state, config resourceModel) bool {
	if !plan.HeadersWOVersion.Equal(state.HeadersWOVersion) {
		return true
	}

	return !config.HeadersWO.IsNull() && origin(plan.URL.ValueString()) != origin(state.URL.ValueString())
}

// origin is where a request goes: scheme, host and port, the port filled in
// for the scheme when the URL leaves it out.
func origin(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return raw
	}

	scheme := strings.ToLower(parsed.Scheme)

	port := parsed.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[scheme]
	}

	return scheme + "://" + strings.ToLower(parsed.Hostname()) + ":" + port
}

func statusFromEnabled(enabled bool) rustrakapi.UptimeMonitorStatus {
	if enabled {
		return rustrakapi.UptimeMonitorStatusActive
	}

	return rustrakapi.UptimeMonitorStatusDisabled
}

// readFrom copies what the API returns into the model. The headers are not
// read: every response masks their values.
func (m *resourceModel) readFrom(monitor *rustrakapi.UptimeMonitorResponse) diag.Diagnostics {
	var diags diag.Diagnostics

	check := monitor.Config

	m.ID = types.StringValue(monitor.Id.String())
	m.Name = types.StringValue(monitor.Name)
	m.Environment = types.StringValue(monitor.Environment)
	m.Enabled = types.BoolValue(monitor.Status == rustrakapi.UptimeMonitorStatusActive)
	m.URL = types.StringValue(check.Url)
	m.Method = types.StringValue(string(check.Method))
	m.Body = common.StringFromNullable(check.Body)
	m.IntervalSeconds = types.Int64Value(int64(check.IntervalSeconds))
	m.TimeoutMS = types.Int64Value(int64(check.TimeoutMs))
	m.DowntimeThreshold = types.Int64Value(int64(check.DowntimeThreshold))
	m.RecoveryThreshold = types.Int64Value(int64(check.RecoveryThreshold))
	m.TraceSampling = types.BoolValue(check.TraceSampling)

	assertion, err := assertionFromAPI(check.Assertion)
	if err != nil {
		diags.AddError("Unable to read the uptime assertion", err.Error())
	}

	m.Assertion = assertion

	return diags
}

// requestSize is the size of the check's request as Rustrak counts it
// (Sentry's compute_http_request_size): request line, headers and body. It
// reports false while any of them is unknown.
func requestSize(ctx context.Context, config resourceModel) (int, bool) {
	if config.URL.IsUnknown() || config.Method.IsUnknown() || config.Body.IsUnknown() || config.HeadersWO.IsUnknown() {
		return 0, false
	}

	method := config.Method.ValueString()
	if config.Method.IsNull() {
		method = defaultMethod
	}

	size := len(method) + 1 + len(config.URL.ValueString()) + len(" HTTP/1.1\r\n")

	headers := map[string]types.String{}
	if !config.HeadersWO.IsNull() {
		if diags := config.HeadersWO.ElementsAs(ctx, &headers, false); diags.HasError() {
			return 0, false
		}
	}

	for name, value := range headers {
		if value.IsUnknown() {
			return 0, false
		}

		size += len(name) + len(value.ValueString()) + 2
	}

	if !config.Body.IsNull() {
		size += len(config.Body.ValueString()) + 2
	}

	return size, true
}
