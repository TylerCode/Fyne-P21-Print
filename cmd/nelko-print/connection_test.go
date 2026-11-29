package main

import (
	"sync/atomic"
	"testing"
	"time"

	"nelko-print/internal/printer"
)

// fakePort records whether it was closed.
type fakePort struct{ closed atomic.Bool }

func (f *fakePort) Read([]byte) (int, error)    { return 0, nil }
func (f *fakePort) Write(b []byte) (int, error) { return len(b), nil }
func (f *fakePort) Close() error                { f.closed.Store(true); return nil }
func (f *fakePort) ResetInputBuffer() error     { return nil }

func waitClosed(t *testing.T, f *fakePort) {
	t.Helper()
	for i := 0; i < 100 && !f.closed.Load(); i++ {
		time.Sleep(5 * time.Millisecond)
	}
	if !f.closed.Load() {
		t.Fatal("connection was not closed")
	}
}

func TestSessionInstallsCurrentConnection(t *testing.T) {
	a := &App{}
	id := a.beginSession()
	if !a.connectionBusy() || a.currentPrinter() != nil {
		t.Fatal("connecting should be busy with no printer yet")
	}
	p := printer.NewWithPort(&fakePort{}, "test", "")
	if !a.completeSession(id, p, nil) || a.currentPrinter() != p {
		t.Fatal("current attempt should install its printer")
	}
}

// A connect that finishes after the user cancelled must not revive the
// connection; it is closed instead.
func TestLateConnectAfterCancelIsClosed(t *testing.T) {
	a := &App{}
	id := a.beginSession()
	a.endSession() // user pressed Cancel
	port := &fakePort{}
	if a.completeSession(id, printer.NewWithPort(port, "late", ""), nil) {
		t.Fatal("superseded attempt was installed")
	}
	if a.currentPrinter() != nil || a.connectionBusy() {
		t.Fatal("state changed by a superseded attempt")
	}
	waitClosed(t, port)
}

func TestFailAfterCancelIsIgnored(t *testing.T) {
	a := &App{}
	id := a.beginSession()
	a.endSession()
	newer := a.beginSession() // user started another attempt
	if a.failSession(id) {
		t.Fatal("old failure should be ignored")
	}
	if !a.connectionBusy() || !a.sessionCurrent(newer) {
		t.Fatal("old failure disturbed the newer attempt")
	}
}

func TestEndSessionReturnsConnectionToClose(t *testing.T) {
	a := &App{}
	id := a.beginSession()
	p := printer.NewWithPort(&fakePort{}, "x", "")
	a.completeSession(id, p, nil)
	got, _ := a.endSession()
	if got != p || a.currentPrinter() != nil || a.sessionCurrent(id) {
		t.Fatal("endSession should clear the state and hand back the printer")
	}
}

// The reconnect on app start must not cancel a connection the user began.
func TestIdleSessionOnlyWhenIdle(t *testing.T) {
	a := &App{}
	user := a.beginSession()
	if _, ok := a.beginIdleSession(); ok {
		t.Fatal("automatic connect started while the user was connecting")
	}
	if !a.sessionCurrent(user) {
		t.Fatal("the user's attempt was superseded")
	}
	a.failSession(user)
	if _, ok := a.beginIdleSession(); !ok {
		t.Fatal("automatic connect should start when idle")
	}
}

// Cancel during an automatic reconnect attempt stops the reconnecting.
func TestReconnectStopsAfterCancel(t *testing.T) {
	a := &App{}
	a.endSession() // link lost
	watch := a.conn.session
	id, ok := a.continueSession(watch)
	if !ok {
		t.Fatal("first reconnect attempt should start")
	}
	a.endSession() // user pressed Cancel while it ran
	a.failSession(id)
	if _, ok := a.continueSession(id); ok {
		t.Fatal("reconnecting went on after Cancel")
	}
	// Without Cancel, a failed attempt leads to the next one.
	a2 := &App{}
	id2, _ := a2.continueSession(a2.conn.session)
	a2.failSession(id2)
	if _, ok := a2.continueSession(id2); !ok {
		t.Fatal("reconnecting should go on after a failed attempt")
	}
}

func TestAutoConnectTarget(t *testing.T) {
	for _, tc := range []struct {
		n, remembered int
		appStart      bool
		want          int
	}{
		{0, -1, true, -1},
		{1, -1, true, 0},  // the only printer, even if not remembered
		{1, -1, false, 0}, // also after a scan the user started
		{2, 1, true, 1},   // the remembered one on app start
		{2, 1, false, -1}, // the user scanned: let them pick
		{2, -1, true, -1},
	} {
		if got := autoConnectTarget(tc.n, tc.remembered, tc.appStart); got != tc.want {
			t.Errorf("autoConnectTarget(%d, %d, %v) = %d, want %d", tc.n, tc.remembered, tc.appStart, got, tc.want)
		}
	}
}
