package dexidp

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestPublicRequiresReplace(t *testing.T) {
	cases := []struct {
		name  string
		state types.Bool
		plan  types.Bool
		want  bool
	}{
		{"unrecorded state to confidential", types.BoolNull(), types.BoolValue(false), false},
		{"unrecorded state to public", types.BoolNull(), types.BoolValue(true), true},
		{"confidential to public", types.BoolValue(false), types.BoolValue(true), true},
		{"public to confidential", types.BoolValue(true), types.BoolValue(false), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resp := &boolplanmodifier.RequiresReplaceIfFuncResponse{}
			publicRequiresReplace(context.Background(), planmodifier.BoolRequest{StateValue: c.state, PlanValue: c.plan}, resp)
			if resp.RequiresReplace != c.want {
				t.Errorf("RequiresReplace = %v, want %v", resp.RequiresReplace, c.want)
			}
		})
	}
}
