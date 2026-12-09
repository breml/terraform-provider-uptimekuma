package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

// TestMicrosoftGraphHTMLBody covers reading html_body back: a stored false stays null while the
// prior value is null, and every other combination reads back as stored.
func TestMicrosoftGraphHTMLBody(t *testing.T) {
	tests := []struct {
		name  string
		value *bool
		prior types.Bool
		want  types.Bool
	}{
		{name: "absent, prior null", value: nil, prior: types.BoolNull(), want: types.BoolNull()},
		{name: "false, prior null", value: new(false), prior: types.BoolNull(), want: types.BoolNull()},
		{name: "false, prior false", value: new(false), prior: types.BoolValue(false), want: types.BoolValue(false)},
		{name: "false, prior true", value: new(false), prior: types.BoolValue(true), want: types.BoolValue(false)},
		{name: "true, prior null", value: new(true), prior: types.BoolNull(), want: types.BoolValue(true)},
		{name: "absent, prior false", value: nil, prior: types.BoolValue(false), want: types.BoolNull()},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := microsoftGraphHTMLBody(tt.value, tt.prior)
			if !got.Equal(tt.want) {
				t.Errorf("microsoftGraphHTMLBody() = %v, want %v", got, tt.want)
			}
		})
	}
}
