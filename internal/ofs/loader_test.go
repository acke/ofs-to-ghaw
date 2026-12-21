package ofs_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/acke/ofs-to-ghaw/internal/ofs"
)

func TestLoadAndValidateAcmeFactory(t *testing.T) {
	dir := filepath.Join("..", "..", "examples", "acme-factory")
	bundle, err := ofs.Load(dir)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	issues := ofs.Validate(bundle)
	if ofs.HasErrors(issues) {
		for _, iss := range issues {
			t.Errorf("unexpected validation issue: %s", iss)
		}
	}

	if bundle.Factory.Name != "acme-engineering" {
		t.Fatalf("got factory name %q, want acme-engineering", bundle.Factory.Name)
	}
	if bundle.Foreman() == nil || bundle.Foreman().Slug != "foreman" {
		t.Fatalf("expected foreman worker, got %v", bundle.Foreman())
	}

	// Verify OFS §4 skill precedence: worker skill overrides factory skill of the same name.
	autofix := bundle.Automations["pr-autofix"]
	if autofix == nil {
		t.Fatal("missing pr-autofix automation")
	}
	eff := bundle.ResolveAutomation(autofix)
	var foundOverride bool
	for _, sk := range eff.Skills {
		if sk.Name == "safe-patching" {
			if strings.Contains(sk.Body, "Respect PR author replies") {
				foundOverride = true
			} else {
				t.Errorf("expected worker-scoped safe-patching override, got factory default: %q", sk.Body)
			}
		}
	}
	if !foundOverride {
		t.Fatal("did not find safe-patching skill in resolved automation")
	}
}

func TestValidateRejectsMultipleForemen(t *testing.T) {
	b := &ofs.FactoryBundle{
		Factory: ofs.Factory{
			SchemaVersion: "0.2.0",
			Name:          "broken",
			Repositories:  []ofs.Repository{{Owner: "a", Name: "b"}},
		},
		Workers: map[string]*ofs.Worker{
			"f1": {Slug: "f1", WorkerRole: "foreman"},
			"f2": {Slug: "f2", WorkerRole: "foreman"},
		},
	}
	issues := ofs.Validate(b)
	if !ofs.HasErrors(issues) {
		t.Fatal("expected error for 2 foremen, got none")
	}
}
