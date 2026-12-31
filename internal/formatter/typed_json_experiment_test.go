//go:build nutria_experimental_typed_json

package formatter

import "testing"

func TestFormatTypedJSONContracts(t *testing.T) {
	src := `pkg main
import enc/json
record R { tags : List [ String ? ], vals : Dict [ String , Int ] }
fun Main(){let _ = json.Schema( R )}
`
	got, err := Format("main.nutria", src)
	if err != nil {
		t.Fatal(err)
	}
	want := `pkg main
import enc/json
record R { tags: List[String?], vals: Dict[String, Int] }
fun Main() { let _ = json.Schema(R) }
`
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	again, err := Format("main.nutria", got)
	if err != nil || again != got {
		t.Fatalf("idempotence: %q %v", again, err)
	}
}
