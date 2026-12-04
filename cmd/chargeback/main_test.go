package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestDemoMatchesGolden(t *testing.T) {
	var out bytes.Buffer
	if err := run(nil, &out); err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/demo.golden")
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != string(want) {
		t.Fatalf("output changed; regenerate with: go run ./cmd/chargeback > cmd/chargeback/testdata/demo.golden\n%s", out.String())
	}
}

func TestCodesAndUsage(t *testing.T) {
	var out bytes.Buffer
	if err := run([]string{"codes"}, &out); err != nil || !strings.Contains(out.String(), "4837") {
		t.Fatal(err, out.String())
	}
	if err := run([]string{"nope"}, &out); err == nil {
		t.Fatal("no usage error")
	}
	if brl(-1505) != "-R$ 15,05" {
		t.Fatal(brl(-1505))
	}
}
