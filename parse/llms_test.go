package parse

import (
	"reflect"
	"testing"
)

func TestParseLLMS(t *testing.T) {
	body := []byte(`# Documentation

- [Quick start](https://docs.example/quick-start.md)
- [Guide](</guide/overview.md> "optional title")
- [Nested index](./llms-full.txt)
- [Duplicate](https://docs.example/quick-start.md)
` + "```md\n[Example](https://ignored.example/page)\n```\n")
	want := []string{
		"https://docs.example/quick-start.md",
		"/guide/overview.md",
		"./llms-full.txt",
	}
	if got := ParseLLMS(body); !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseLLMS() = %v, want %v", got, want)
	}
}
