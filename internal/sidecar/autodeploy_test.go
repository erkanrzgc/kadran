package sidecar

import (
	"encoding/json"
	"testing"
)

func TestAutoDeployRequiresExplicitBoolean(t *testing.T) {
	for _, v := range []string{"", "null", "true", "false", "1"} {
		p := map[string]any{"target": "test", "app_id": "blog"}
		if v != "" {
			p["enabled"] = json.RawMessage(v)
		}
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		_, err = decodeManagement("apps.autoDeploy", raw)
		if (err == nil) != (v == "true" || v == "false") {
			t.Fatal(v, err)
		}
	}
}
