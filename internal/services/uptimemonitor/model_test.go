// SPDX-License-Identifier: MPL-2.0

package uptimemonitor

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

func plannedMonitor(change func(*resourceModel)) resourceModel {
	plan := resourceModel{
		Name:              types.StringValue("API"),
		Environment:       types.StringValue("production"),
		URL:               types.StringValue("https://api.example.com/health"),
		Method:            types.StringValue("GET"),
		Body:              types.StringNull(),
		IntervalSeconds:   types.Int64Value(60),
		TimeoutMS:         types.Int64Value(5000),
		DowntimeThreshold: types.Int64Value(3),
		RecoveryThreshold: types.Int64Value(1),
		TraceSampling:     types.BoolValue(false),
		Enabled:           types.BoolValue(true),
		HeadersWO:         types.MapNull(types.StringType),
		HeadersWOVersion:  types.Int64Null(),
	}

	if change != nil {
		change(&plan)
	}

	return plan
}

func withHeaders(headers map[string]string) func(*resourceModel) {
	return func(m *resourceModel) {
		values := map[string]attr.Value{}
		for name, value := range headers {
			values[name] = types.StringValue(value)
		}

		m.HeadersWO = types.MapValueMust(types.StringType, values)
	}
}

func marshal(t *testing.T, body any) string {
	t.Helper()

	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}

	return string(encoded)
}

func TestCreateRequestSendsSortedHeaders(t *testing.T) {
	t.Parallel()

	plan := plannedMonitor(nil)
	config := plannedMonitor(withHeaders(map[string]string{"X-Token": "secret", "Accept": "text/plain"}))

	body, diags := createRequest(context.Background(), plan, config)
	if diags.HasError() {
		t.Fatal(diags)
	}

	got := marshal(t, body)
	want := `{"config":{"assertion":null,"body":"","downtime_threshold":3,"headers":[["Accept","text/plain"],["X-Token","secret"]],` +
		`"interval_seconds":60,"method":"GET","recovery_threshold":1,"timeout_ms":5000,"trace_sampling":false,` +
		`"url":"https://api.example.com/health"},"environment":"production","name":"API"}`

	if got != want {
		t.Errorf("createRequest() =\n%s\nwant\n%s", got, want)
	}
}

func TestUpdateRequestHeaders(t *testing.T) {
	t.Parallel()

	plan := plannedMonitor(func(m *resourceModel) {
		m.Body = types.StringValue("ping")
		m.Enabled = types.BoolValue(false)
	})

	tests := []struct {
		name        string
		config      resourceModel
		withHeaders bool
		want        string
	}{
		{
			name:        "left out keeps the stored ones",
			config:      plannedMonitor(withHeaders(map[string]string{"X-Token": "secret"})),
			withHeaders: false,
			want: `{"config":{"assertion":null,"body":"ping","downtime_threshold":3,"interval_seconds":60,"method":"GET",` +
				`"recovery_threshold":1,"timeout_ms":5000,"trace_sampling":false,` +
				`"url":"https://api.example.com/health"},"environment":"production","name":"API","status":"disabled"}`,
		},
		{
			name:        "sent with values",
			config:      plannedMonitor(withHeaders(map[string]string{"X-Token": "secret"})),
			withHeaders: true,
			want: `{"config":{"assertion":null,"body":"ping","downtime_threshold":3,"headers":[["X-Token","secret"]],` +
				`"interval_seconds":60,"method":"GET","recovery_threshold":1,"timeout_ms":5000,` +
				`"trace_sampling":false,"url":"https://api.example.com/health"},"environment":"production",` +
				`"name":"API","status":"disabled"}`,
		},
		{
			name:        "sent without any removes them",
			config:      plannedMonitor(nil),
			withHeaders: true,
			want: `{"config":{"assertion":null,"body":"ping","downtime_threshold":3,"headers":[],"interval_seconds":60,` +
				`"method":"GET","recovery_threshold":1,"timeout_ms":5000,"trace_sampling":false,` +
				`"url":"https://api.example.com/health"},"environment":"production","name":"API","status":"disabled"}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			body, diags := updateRequest(context.Background(), plan, test.config, test.withHeaders)
			if diags.HasError() {
				t.Fatal(diags)
			}

			if got := marshal(t, body); got != test.want {
				t.Errorf("updateRequest() =\n%s\nwant\n%s", got, test.want)
			}
		})
	}
}

func TestSendHeaders(t *testing.T) {
	t.Parallel()

	state := plannedMonitor(func(m *resourceModel) { m.HeadersWOVersion = types.Int64Value(1) })
	headers := withHeaders(map[string]string{"X-Token": "secret"})

	tests := []struct {
		name   string
		url    string
		bump   bool
		config func(*resourceModel)
		want   bool
	}{
		{name: "nothing changed", url: "https://api.example.com/health", config: headers, want: false},
		{name: "another path", url: "https://api.example.com/ready", config: headers, want: false},
		{name: "default port spelled out", url: "https://API.example.com:443/health", config: headers, want: false},
		{name: "version changed", url: "https://api.example.com/health", bump: true, config: headers, want: true},
		{name: "version changed without headers", url: "https://api.example.com/health", bump: true, want: true},
		{name: "another host", url: "https://status.example.com/health", config: headers, want: true},
		{name: "another scheme", url: "http://api.example.com/health", config: headers, want: true},
		{name: "another port", url: "https://api.example.com:8443/health", config: headers, want: true},
		{name: "another host without headers", url: "https://status.example.com/health", want: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			plan := plannedMonitor(func(m *resourceModel) {
				m.URL = types.StringValue(test.url)
				m.HeadersWOVersion = state.HeadersWOVersion

				if test.bump {
					m.HeadersWOVersion = types.Int64Value(2)
				}
			})

			config := plannedMonitor(test.config)

			if got := sendHeaders(plan, state, config); got != test.want {
				t.Errorf("sendHeaders() = %t, want %t", got, test.want)
			}
		})
	}
}

func TestRequestSize(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	// "GET" + " " + 30-byte URL + " HTTP/1.1\r\n" = 45.
	bare := plannedMonitor(func(m *resourceModel) { m.Method = types.StringNull() })
	if size, known := requestSize(ctx, bare); !known || size != 45 {
		t.Errorf("requestSize() = %d, %t, want 45, true", size, known)
	}

	// 45 + "X-Token" and "secret" + 2 + "ping" + 2 = 66.
	full := plannedMonitor(func(m *resourceModel) {
		withHeaders(map[string]string{"X-Token": "secret"})(m)
		m.Body = types.StringValue("ping")
	})
	if size, known := requestSize(ctx, full); !known || size != 66 {
		t.Errorf("requestSize() = %d, %t, want 66, true", size, known)
	}

	unknown := plannedMonitor(func(m *resourceModel) {
		m.HeadersWO = types.MapValueMust(types.StringType, map[string]attr.Value{"X-Token": types.StringUnknown()})
	})
	if _, known := requestSize(ctx, unknown); known {
		t.Error("an unknown header value must leave the size unknown")
	}
}

func TestReadFrom(t *testing.T) {
	t.Parallel()

	var monitor rustrakapi.UptimeMonitorResponse

	err := json.Unmarshal([]byte(`{
		"id": "6f1c2e8a-3b4d-4e5f-8a9b-0c1d2e3f4a5b",
		"name": "API",
		"environment": "staging",
		"status": "disabled",
		"uptime_status": "ok",
		"config": {
			"url": "https://api.example.com/health",
			"method": "HEAD",
			"headers": [["X-Token", "****"]],
			"body": null,
			"interval_seconds": 300,
			"timeout_ms": 2000,
			"downtime_threshold": 2,
			"recovery_threshold": 4,
			"trace_sampling": true
		},
		"next_check_at": null,
		"last_checked_at": null,
		"created_at": "2026-12-02T10:00:00Z"
	}`), &monitor)
	if err != nil {
		t.Fatal(err)
	}

	var model resourceModel
	model.readFrom(&monitor)

	want := resourceModel{
		ID:                types.StringValue("6f1c2e8a-3b4d-4e5f-8a9b-0c1d2e3f4a5b"),
		Name:              types.StringValue("API"),
		Environment:       types.StringValue("staging"),
		URL:               types.StringValue("https://api.example.com/health"),
		Method:            types.StringValue("HEAD"),
		Body:              types.StringNull(),
		IntervalSeconds:   types.Int64Value(300),
		TimeoutMS:         types.Int64Value(2000),
		DowntimeThreshold: types.Int64Value(2),
		RecoveryThreshold: types.Int64Value(4),
		TraceSampling:     types.BoolValue(true),
		Enabled:           types.BoolValue(false),
	}

	if !reflect.DeepEqual(model, want) {
		t.Errorf("readFrom() =\n%+v\nwant\n%+v", model, want)
	}
}

func TestIdentityFromImportID(t *testing.T) {
	t.Parallel()

	identity, diags := identityFromImportID("42/6F1C2E8A-3B4D-4E5F-8A9B-0C1D2E3F4A5B")
	if diags.HasError() {
		t.Fatal(diags)
	}

	if identity.ProjectID.ValueInt64() != 42 || identity.ID.ValueString() != "6f1c2e8a-3b4d-4e5f-8a9b-0c1d2e3f4a5b" {
		t.Errorf("identityFromImportID() = %+v, want project 42 and the UUID in lowercase", identity)
	}

	for _, importID := range []string{"42", "42/", "x/6f1c2e8a-3b4d-4e5f-8a9b-0c1d2e3f4a5b", "42/not-a-uuid"} {
		if _, diags := identityFromImportID(importID); !diags.HasError() {
			t.Errorf("identityFromImportID(%q) must be an error", importID)
		}
	}
}
