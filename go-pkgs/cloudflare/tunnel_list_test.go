package cloudflare

import "testing"

// cloudflared writes its upgrade warning to the same stream as the JSON, so the
// array has to be located by content and not by "the first bracket".
func TestDecodeTunnelListSkipsWarnings(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   string
		want int
	}{
		{"clean", `[{"id":"a","name":"eluc-ports-1"}]`, 1},
		{"warning first", `{"level":"warn","message":"outdated"}` + "\n" + `[{"id":"a","name":"eluc-ports-1"}]`, 1},
		{"warning with brackets first", `{"level":"warn","message":"use [x] now"}` + "\n" + `[{"id":"a","name":"eluc-ports-1"},{"id":"b","name":"other"}]`, 2},
		{"empty", `[]`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := decodeTunnelList([]byte(tc.in))
			if !ok {
				t.Fatalf("no array decoded from %q", tc.in)
			}
			if len(got) != tc.want {
				t.Fatalf("tunnels = %d, want %d", len(got), tc.want)
			}
		})
	}
	if _, ok := decodeTunnelList([]byte(`{"level":"warn"}`)); ok {
		t.Fatal("a warning alone is not a tunnel list")
	}
}
