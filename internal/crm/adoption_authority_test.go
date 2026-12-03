package crm

import (
	"errors"
	"testing"
)

func TestExternalAuthorityRevalidatedAtDispatch(t *testing.T) {
	s, c, d := ftStore(t)
	a, e := exec[Action](t, s, "planner", c, Command{Key: "authority-plan", Operation: "plan_action", Action: &ActionInput{OpportunityID: d.ID, Channel: "email", Recipient: "synthetic@example.test", Body: "Hello"}})
	if e != nil {
		t.Fatal(e)
	}
	_, e = exec[Action](t, s, "approver", c, Command{Key: "authority-old-approval", Operation: "grant_approval", Grant: &GrantInput{ActionID: a.ID, PayloadHash: a.PayloadHash, Decision: "approve", Note: "Synthetic owner confirmed"}})
	if e != nil {
		t.Fatal(e)
	}
	c.Execution.RequireExternalAuthority = true
	c.Execution.ExternalAuthorities = []string{"donna"}
	c.Execution.AutoApprove = []string{"*"}
	if !c.needsApproval("email") {
		t.Fatal("auto-approve bypassed external authority")
	}
	dispatch := Command{Key: "authority-dispatch", Operation: "begin_dispatch", Dispatch: &DispatchInput{a.ID, a.PayloadHash}}
	if _, e = s.Execute("sender", c, dispatch); !errors.Is(e, ErrApproval) {
		t.Fatal("old authority-free approval accepted", e)
	}
	a, e = exec[Action](t, s, "planner", c, Command{Key: "authority-plan-current", Operation: "plan_action", Action: &ActionInput{OpportunityID: d.ID, Channel: "email", Recipient: "synthetic@example.test", Body: "Hello again"}})
	if e != nil {
		t.Fatal(e)
	}
	dispatch.Dispatch = &DispatchInput{a.ID, a.PayloadHash}
	_, e = exec[Action](t, s, "approver", c, Command{Key: "authority-new-approval", Operation: "grant_approval", Grant: &GrantInput{ActionID: a.ID, PayloadHash: a.PayloadHash, Decision: "approve", Note: "Synthetic authority confirmed", Authority: "donna", AuthorityRef: "synthetic-ref"}})
	if e != nil {
		t.Fatal(e)
	}
	c.Execution.ExternalAuthorities = []string{"other"}
	if _, e = s.Execute("sender", c, dispatch); !errors.Is(e, ErrApproval) {
		t.Fatal("revoked authority accepted", e)
	}
	c.Execution.ExternalAuthorities = []string{"donna"}
	if result, e := exec[DispatchResult](t, s, "sender", c, dispatch); e != nil || !result.SendAuthorized {
		t.Fatal(result, e)
	}
}
