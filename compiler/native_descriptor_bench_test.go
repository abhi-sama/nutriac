package compiler

import (
	"encoding/json"
	"testing"
)

func BenchmarkNativeDescriptorDoc(b *testing.B) {
	for _, query := range []string{"text.TryLoad", "math.Min", "text.Split", "list.Map", "io/text", "math", ""} {
		name := query
		if name == "" {
			name = "overview"
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				doc, err := Document(query)
				if err != nil {
					b.Fatal(err)
				}
				if _, err := json.Marshal(doc); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
