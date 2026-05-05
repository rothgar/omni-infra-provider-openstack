package provider

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestData_Unmarshal(t *testing.T) {
	input := `
flavor: m1.large
network: External
`
	var data Data
	if err := yaml.Unmarshal([]byte(input), &data); err != nil {
		t.Fatalf("failed to unmarshal: %v", err)
	}
	if data.Flavor != "m1.large" {
		t.Errorf("expected flavor m1.large, got %s", data.Flavor)
	}
	if data.Network != "External" {
		t.Errorf("expected network External, got %s", data.Network)
	}
}

func TestData_UnmarshalEmpty(t *testing.T) {
	var data Data
	if err := yaml.Unmarshal([]byte("{}"), &data); err != nil {
		t.Fatalf("failed to unmarshal: %v", err)
	}
	if data.Flavor != "" {
		t.Errorf("expected empty flavor, got %s", data.Flavor)
	}
	if data.Network != "" {
		t.Errorf("expected empty network, got %s", data.Network)
	}
}

func TestData_Marshal(t *testing.T) {
	data := Data{Flavor: "gen2.medium", Network: "my-net"}
	out, err := yaml.Marshal(&data)
	if err != nil {
		t.Fatalf("failed to marshal: %v", err)
	}
	s := string(out)
	if !strings.Contains(s, "flavor: gen2.medium") {
		t.Errorf("expected flavor in output, got: %s", s)
	}
	if !strings.Contains(s, "network: my-net") {
		t.Errorf("expected network in output, got: %s", s)
	}
}
