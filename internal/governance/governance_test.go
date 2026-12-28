package governance

import (
	"strings"
	"testing"
)

func TestRoster(t *testing.T) {
	valid := `{"version":1,"monarca":"m1","administradores":["m2"],"diretor":"","conselho_editorial":[],"membros":{"m1":{"nome":"Monarch","whatsapp_ids":["123@lid","456@s.whatsapp.net"]},"m2":{"nome":"Admin","whatsapp_ids":[]}}}`
	g, e := Parse([]byte(valid))
	if e != nil {
		t.Fatal(e)
	}
	if len(g.MonarchIDs()) != 2 || !strings.Contains(g.Display(), "Monarch") || strings.Contains(g.Display(), "123@lid") {
		t.Fatal("invalid public display")
	}
	for _, raw := range []string{strings.Replace(valid, "456@s.whatsapp.net", "456@g.us", 1), strings.Replace(valid, "m1\",\"administradores", "unknown\",\"administradores", 1), strings.Replace(valid, `"whatsapp_ids":[]`, `"whatsapp_ids":["123@lid"]`, 1)} {
		if _, e = Parse([]byte(raw)); e == nil {
			t.Fatal("invalid roster accepted")
		}
	}
	g, e = Parse([]byte(`{"version":1,"monarca":"","administradores":[],"diretor":"","conselho_editorial":[],"membros":{}}`))
	if e != nil || len(g.MonarchIDs()) != 0 {
		t.Fatal("bootstrap roster failed")
	}
}
