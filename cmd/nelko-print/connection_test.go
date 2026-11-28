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
