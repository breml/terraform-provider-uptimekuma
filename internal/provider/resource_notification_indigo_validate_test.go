package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// TestValidateIndigoTarget covers the check that at least one of variable_id and
// action_group_id is set, skipping it while either is only known after apply.
func TestValidateIndigoTarget(t *testing.T) {
	tests := []struct {
		name          string
		variableID    types.Int64
		actionGroupID types.Int64
		wantError     bool
	}{
		{
			name:          "neither set",
			variableID:    types.Int64Null(),
			actionGroupID: types.Int64Null(),
			wantError:     true,
		},
		{
			name:          "variable only",
			variableID:    types.Int64Value(1),
			actionGroupID: types.Int64Null(),
		},
		{
			name:          "action group only",
			variableID:    types.Int64Null(),
			actionGroupID: types.Int64Value(2),
		},
		{
			name:          "both set",
			variableID:    types.Int64Value(1),
			actionGroupID: types.Int64Value(2),
		},
		{
			name:          "variable unknown",
			variableID:    types.Int64Unknown(),
			actionGroupID: types.Int64Null(),
		},
		{
			name:          "action group unknown",
			variableID:    types.Int64Null(),
			actionGroupID: types.Int64Unknown(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := NotificationIndigoResourceModel{
				VariableID:    tt.variableID,
				ActionGroupID: tt.actionGroupID,
			}

			var diags diag.Diagnostics

			validateIndigoTarget(&config, &diags)

			if diags.HasError() != tt.wantError {
				t.Fatalf("got error %v, want error %v: %v", diags.HasError(), tt.wantError, diags)
			}

			if !tt.wantError {
				return
			}

			withPath, ok := diags[0].(diag.DiagnosticWithPath)
			if !ok {
				t.Fatalf("diagnostic %q has no attribute path", diags[0].Summary())
			}

			if got := withPath.Path().String(); got != "variable_id" {
				t.Errorf("error is for %q, want %q", got, "variable_id")
			}
		})
	}
}
