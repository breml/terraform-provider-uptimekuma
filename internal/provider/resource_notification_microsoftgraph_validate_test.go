package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// TestValidateMicrosoftGraphRecipients covers the check that at least one of to, cc and bcc holds
// an address, skipping it while any of them is only known after apply.
func TestValidateMicrosoftGraphRecipients(t *testing.T) {
	tests := []struct {
		name      string
		to        types.String
		cc        types.String
		bcc       types.String
		wantError bool
	}{
		{
			name:      "none set",
			to:        types.StringNull(),
			cc:        types.StringNull(),
			bcc:       types.StringNull(),
			wantError: true,
		},
		{
			name:      "only empty or blank values",
			to:        types.StringValue(""),
			cc:        types.StringValue("  "),
			bcc:       types.StringNull(),
			wantError: true,
		},
		{
			name: "to only",
			to:   types.StringValue("alerts@example.com"),
			cc:   types.StringNull(),
			bcc:  types.StringNull(),
		},
		{
			name: "cc only",
			to:   types.StringNull(),
			cc:   types.StringValue("team@example.com"),
			bcc:  types.StringNull(),
		},
		{
			name: "bcc only",
			to:   types.StringNull(),
			cc:   types.StringNull(),
			bcc:  types.StringValue("audit@example.com"),
		},
		{
			name: "to unknown",
			to:   types.StringUnknown(),
			cc:   types.StringNull(),
			bcc:  types.StringNull(),
		},
		{
			name: "bcc unknown",
			to:   types.StringNull(),
			cc:   types.StringNull(),
			bcc:  types.StringUnknown(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := NotificationMicrosoftGraphResourceModel{
				To:  tt.to,
				CC:  tt.cc,
				BCC: tt.bcc,
			}

			var diags diag.Diagnostics

			validateMicrosoftGraphRecipients(&config, &diags)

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

			if got := withPath.Path().String(); got != "to" {
				t.Errorf("error is for %q, want %q", got, "to")
			}
		})
	}
}
