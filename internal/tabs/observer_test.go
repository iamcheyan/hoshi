package tabs

import "testing"

func TestObserverInputCannotStealOwner(t *testing.T) {
	session, other := &Session{}, &Session{}
	shared := &Shared{native: make(map[*Session]*frontend)}
	owner := &frontend{shared: shared}
	observer := &frontend{shared: shared}
	owner.host.views = []View{{ID: "one", Open: true, Session: session}}
	observer.host.views = owner.host.views
	if !owner.claim(session) {
		t.Fatal("owner claim failed")
	}
	for _, data := range []string{"text", "\r", "\x03", "\x1b[200~paste\x1b[201~", "\x1b[<0;2;2M"} {
		observer.appendInput(session, []byte(data))
		if shared.native[session] != owner || len(observer.writes) != 0 {
			t.Fatalf("observer gained input for %q", data)
		}
	}
	owner.appendInput(session, []byte("owner"))
	if len(owner.writes) != 1 {
		t.Fatal("owner input blocked")
	}
	observer.host.views = append(observer.host.views, View{ID: "two", Open: true, Session: other})
	observer.appendInput(other, []byte("parallel"))
	if shared.native[other] != observer || len(observer.writes) != 1 {
		t.Fatal("independent session blocked")
	}
	shared.native[session] = nil // disconnect releases the lease
	observer.appendInput(session, []byte("takeover"))
	if shared.native[session] != observer {
		t.Fatal("released lease was not acquired")
	}
	if !owner.readOnlyInput(session, []byte("stale")) {
		t.Fatal("old owner retained write access")
	}
}

func TestFrontendHiddenAndSelectionAreLocal(t *testing.T) {
	base := &fakeController{active: "one", views: []View{{ID: "one", Open: true}, {ID: "two", Open: true}}}
	first, second := &frontendController{Controller: base}, &frontendController{Controller: base}
	first.Views()
	second.Views()
	first.Action("close", "one")
	a, selectedA := first.Views()
	b, selectedB := second.Views()
	if a[0].Open || !b[0].Open || !base.views[0].Open || selectedA != "two" || selectedB != "one" {
		t.Fatalf("layouts leaked: %v %v %s %s", a, b, selectedA, selectedB)
	}
	// The tick path must apply hidden state too.
	a, _ = first.reconcile(base.views, base.active)
	if a[0].Open {
		t.Fatal("tick reopened hidden tab")
	}
	first.Action("select", "one")
	a, selectedA = first.Views()
	if !a[0].Open || selectedA != "one" {
		t.Fatal("local reopen failed")
	}
	first.Action("close-stop", "one")
	if len(base.actions) != 2 || base.actions[1] != [2]string{"stop", "one"} {
		t.Fatalf("unexpected shared actions: %v", base.actions)
	}
}

func TestFrontendSwitchReleasesLease(t *testing.T) {
	session, other := &Session{}, &Session{}
	shared := &Shared{native: make(map[*Session]*frontend)}
	base := &fakeController{active: "one", views: []View{{ID: "one", Open: true, Session: session}, {ID: "two", Open: true, Session: other}}}
	first := &frontend{shared: shared}
	first.controller = frontendController{Controller: base, frontend: first}
	first.controller.Views()
	first.claim(session)
	first.controller.Action("select", "two")
	if shared.native[session] != nil {
		t.Fatal("switch retained lease")
	}
	second := &frontend{shared: shared}
	if !second.claim(session) {
		t.Fatal("takeover failed")
	}
	first.controller.Action("select", "one")
	if shared.native[session] != second {
		t.Fatal("returning window stole lease")
	}
}

func TestBackgroundWorkIncludesOpenLayouts(t *testing.T) {
	for _, status := range []string{"initializing", "running", "waiting", "idle"} {
		c := &fakeController{views: []View{{Open: true, Status: status}}}
		if got := hasBackgroundWork(c); got != (status != "idle") {
			t.Fatalf("status %s: %v", status, got)
		}
	}
}
