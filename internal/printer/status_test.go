package printer

import (
	"bytes"
	"errors"
	"testing"
)

// replyPort answers every query with reply (nothing if empty).
type replyPort struct {
	reply   []byte
	written bytes.Buffer
}

func (r *replyPort) Write(b []byte) (int, error) { return r.written.Write(b) }
func (r *replyPort) Read(b []byte) (int, error)  { return copy(b, r.reply), nil }
func (r *replyPort) Close() error                { return nil }
func (r *replyPort) ResetInputBuffer() error     { return nil }

func TestStatus(t *testing.T) {
	port := &replyPort{reply: []byte{StatusPrinting}}
	p := &Printer{port: port}
	s, err := p.Status()
	if err != nil || s != StatusPrinting {
		t.Fatalf("Status() = %#x, %v", s, err)
	}
	if got := port.written.String(); got != "\x1b!?" {
		t.Errorf("sent %q", got)
	}
	// A printer without status support doesn't answer.
	if _, err := (&Printer{port: &replyPort{}}).Status(); !errors.Is(err, ErrNoStatus) {
		t.Errorf("no reply: %v, want ErrNoStatus", err)
	}
}
