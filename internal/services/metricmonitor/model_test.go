// SPDX-License-Identifier: MPL-2.0

package metricmonitor

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/oapi-codegen/nullable"

	"github.com/janatjak/terraform-provider-rustrak/internal/client/rustrakapi"
)

func plan() resourceModel {
	return resourceModel{
		ProjectID:     types.Int64Value(7),
		Name:          types.StringValue("Slow checkout"),
		MetricName:    types.StringValue("checkout.duration"),
		MetricType:    types.StringValue("distribution"),
		MetricUnit:    types.StringNull(),
		Aggregate:     types.StringValue("p95"),
		Query:         types.StringNull(),
		Environment:   types.StringValue("production"),
		WindowMinutes: types.Int64Value(5),
		Comparison:    types.StringValue("above"),
		Threshold:     types.Float64Value(500.5),
	}
}

// Rustrak replaces a monitor whole, so optional settings left out are sent
// as null.
func TestRequestSendsEverySetting(t *testing.T) {
	t.Parallel()

	got, err := json.Marshal(request(plan()))
	if err != nil {
		t.Fatal(err)
	}

	want := `{"aggregate":"p95","comparison":"above","environment":"production","metric_name":"checkout.duration",` +
		`"metric_type":"distribution","metric_unit":null,"name":"Slow checkout","query":null,"threshold":500.5,` +
		`"window_minutes":5}`

	if string(got) != want {
		t.Errorf("request() =\n%s\nwant\n%s", got, want)
	}
}

func TestReadFrom(t *testing.T) {
	t.Parallel()

	id := uuid.MustParse("6f1c2e8a-3b4d-4e5f-8a9b-0c1d2e3f4a5b")
	monitor := rustrakapi.MetricMonitor{
		Id:            id,
		ProjectId:     7,
		Name:          "Slow checkout",
		MetricName:    "checkout.duration",
		MetricType:    rustrakapi.MetricType("distribution"),
		MetricUnit:    nullable.NewNullNullable[string](),
		Aggregate:     rustrakapi.MetricAggregate("p95"),
		Query:         nullable.NewNullNullable[string](),
		Environment:   nullable.NewNullableWithValue("production"),
		WindowMinutes: 5,
		Comparison:    rustrakapi.ThresholdComparison("above"),
		Threshold:     500.5,
	}

	var model resourceModel

	model.readFrom(&monitor)

	want := plan()
	want.ID = types.StringValue(id.String())

	if !reflect.DeepEqual(model, want) {
		t.Errorf("readFrom() =\n%+v\nwant\n%+v", model, want)
	}
}

func TestAggregatesOfFollowRustrak(t *testing.T) {
	t.Parallel()

	if slices.Contains(aggregatesOf["counter"], "avg") {
		t.Error("a counter has no average in Rustrak")
	}

	if slices.Contains(aggregatesOf["gauge"], "p95") {
		t.Error("a gauge has no percentiles in Rustrak")
	}

	if len(aggregatesOf["distribution"]) != 12 {
		t.Errorf("a distribution takes all 12 aggregates, got %d", len(aggregatesOf["distribution"]))
	}
}

func TestIdentityFromImportID(t *testing.T) {
	t.Parallel()

	identity, diags := identityFromImportID("7/6F1C2E8A-3B4D-4E5F-8A9B-0C1D2E3F4A5B")
	if diags.HasError() {
		t.Fatal(diags)
	}

	if identity.ID.ValueString() != "6f1c2e8a-3b4d-4e5f-8a9b-0c1d2e3f4a5b" || identity.ProjectID.ValueInt64() != 7 {
		t.Errorf("identity = %+v", identity)
	}

	for _, invalid := range []string{"7", "7/not-a-uuid", "x/6f1c2e8a-3b4d-4e5f-8a9b-0c1d2e3f4a5b"} {
		if _, diags := identityFromImportID(invalid); !diags.HasError() {
			t.Errorf("identityFromImportID(%q) must fail", invalid)
		}
	}
}
