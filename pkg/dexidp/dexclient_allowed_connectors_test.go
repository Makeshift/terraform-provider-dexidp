package dexidp

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestAllowedConnectorsRequiresReplace(t *testing.T) {
	list := func(ids ...string) types.List {
		values := make([]attr.Value, len(ids))
		for i, id := range ids {
			values[i] = types.StringValue(id)
		}
		return types.ListValueMust(types.StringType, values)
	}
	null := types.ListNull(types.StringType)

	cases := []struct {
		name  string
		state types.List
		plan  types.List
		want  bool
	}{
		{"unrestricted stays unrestricted", null, null, false},
		{"restriction added", null, list("google"), false},
		{"restriction changed", list("google"), list("google-mcp"), false},
		{"restriction removed", list("google"), null, true},
		{"restriction becomes unknown", list("google"), types.ListUnknown(types.StringType), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resp := &listplanmodifier.RequiresReplaceIfFuncResponse{}
			allowedConnectorsRequiresReplace(context.Background(), planmodifier.ListRequest{StateValue: c.state, PlanValue: c.plan}, resp)
			if resp.RequiresReplace != c.want {
				t.Errorf("RequiresReplace = %v, want %v", resp.RequiresReplace, c.want)
			}
		})
	}
}
