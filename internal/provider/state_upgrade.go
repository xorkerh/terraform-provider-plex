// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"encoding/json"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

// renameUpgrader moves state written under old attribute names to the new
// ones, so a rename doesn't strand existing state files. It works on the
// raw JSON, so it needs no copy of the old schema.
func renameUpgrader(renames map[string]string) resource.StateUpgrader {
	return resource.StateUpgrader{
		StateUpgrader: func(ctx context.Context, req resource.UpgradeStateRequest, resp *resource.UpgradeStateResponse) {
			if req.RawState == nil || req.RawState.JSON == nil {
				resp.Diagnostics.AddError("Can't upgrade state", "The saved state has no JSON to upgrade.")
				return
			}
			b, err := renameKeys(req.RawState.JSON, renames)
			if err != nil {
				resp.Diagnostics.AddError("Can't upgrade state", err.Error())
				return
			}
			resp.DynamicValue = &tfprotov6.DynamicValue{JSON: b}
		},
	}
}

func renameKeys(raw []byte, renames map[string]string) ([]byte, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	for from, to := range renames {
		if v, ok := m[from]; ok {
			m[to] = v
			delete(m, from)
		}
	}
	return json.Marshal(m)
}
