package remnawave

import (
	"encoding/json"
	"testing"
)

func TestPanelUserSquadsRequireKnownObjectArray(t *testing.T) {
	for _, tc := range []struct {
		raw   string
		known bool
		count int
	}{
		{`{"uuid":"u","activeInternalSquads":[]}`, true, 0},
		{`{"uuid":"u","activeInternalSquads":[{"uuid":"s1","name":"One"}]}`, true, 1},
		{`{"uuid":"u"}`, false, 0},
		{`{"uuid":"u","activeInternalSquads":null}`, false, 0},
		{`{"uuid":"u","activeInternalSquads":["s1"]}`, false, 0},
		{`{"uuid":"u","activeInternalSquads":[{}]}`, false, 0},
	} {
		var raw panelUser
		if err := json.Unmarshal([]byte(tc.raw), &raw); err != nil {
			t.Fatal(err)
		}
		p := toPanelUser(&raw)
		if p == nil || p.InternalSquadsKnown != tc.known || tc.known && len(p.InternalSquads) != tc.count {
			t.Fatalf("%s: %+v", tc.raw, p)
		}
	}
}
