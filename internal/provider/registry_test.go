package provider

import "testing"

func TestDefaultRegistryCustomizationIsIsolated(t *testing.T) {
	custom := DefaultRegistry()
	delete(custom, "newapi")
	custom["agentrouter"] = Adapter{}
	fresh := DefaultRegistry()
	if _, ok := fresh["newapi"]; !ok || !fresh["agentrouter"].RequiresFreshLogin {
		t.Fatal("custom registry changed another runner's built-in adapters")
	}
}
