package web

import (
	"testing"

	"github.com/Embernet-ai/hearth/internal/agents"
	"github.com/Embernet-ai/hearth/internal/auth"
)

// A suspended or removed account (a proof user, somebody who left) never sits in the People list unless an admin asks for it.
func TestVisiblePersonsHidesSuspendedUnlessAsked(t *testing.T) {
	in := []auth.Person{
		{PrincipalID: "a", DisplayName: "Real", Status: "active"},
		{PrincipalID: "b", DisplayName: "Hearth Proof-hp-sales", Status: "suspended"},
		{PrincipalID: "c", DisplayName: "CASC live proof (throwaway)", Status: "deleted"},
	}
	got, hidden := visiblePersons(in, false)
	if len(got) != 1 || got[0].PrincipalID != "a" || hidden != 2 {
		t.Fatalf("default list = %v hidden %d, want only the active account and 2 hidden", got, hidden)
	}
	all, hidden := visiblePersons(in, true)
	if len(all) != 3 || hidden != 0 {
		t.Fatalf("filtered list = %d hidden %d, want all 3 and none hidden", len(all), hidden)
	}
}

// The same holds for the Agents page: a suspended agent is out of the list and out of the token picker unless asked for.
func TestVisibleAgentsHidesSuspendedUnlessAsked(t *testing.T) {
	in := []*agents.Agent{{ID: "1", Name: "thoth", Status: "active"}, {ID: "2", Name: "Acceptance agent 557400", Status: "suspended"}}
	got, hidden := visibleAgents(in, false)
	if len(got) != 1 || got[0].ID != "1" || hidden != 1 {
		t.Fatalf("default agents = %v hidden %d", got, hidden)
	}
	if all, h := visibleAgents(in, true); len(all) != 2 || h != 0 {
		t.Fatalf("filtered agents = %d hidden %d", len(all), h)
	}
}

// A picker (the team's add-a-member list, the person page's approver list) never offers a suspended or removed account.
func TestActiveOnlyNeverOffersSuspended(t *testing.T) {
	in := []auth.Person{{PrincipalID: "a", Status: "active"}, {PrincipalID: "b", Status: "suspended"}, {PrincipalID: "c", Status: "deleted"}}
	got := activeOnly(in)
	if len(got) != 1 || got[0].PrincipalID != "a" {
		t.Fatalf("picker offers %v, want only the active account", got)
	}
}
