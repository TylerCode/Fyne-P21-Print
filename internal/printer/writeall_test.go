package printer

import (
	"bytes"
	"testing"
)

// shortPort accepts at most max bytes per Write, like a busy serial port.
type shortPort struct {
	max     int
	written bytes.Buffer
}

func (s *shortPort) Write(b []byte) (int, error) {
	if len(b) > s.max {
		b = b[:s.max]
	}
	return s.written.Write(b)
}
func (s *shortPort) Read([]byte) (int, error) { return 0, nil }
func (s *shortPort) Close() error             { return nil }
func (s *shortPort) ResetInputBuffer() error  { return nil }

func TestPrintSendsWholeJobDespitePartialWrites(t *testing.T) {
	port := &shortPort{max: 7}
	p := &Printer{port: port}
	job := bytes.Repeat([]byte("BITMAP-DATA-"), 300) // 3600 bytes
	if err := p.Print(job); err != nil {
		t.Fatal(err)
	}
	got := port.written.Bytes()
	// Print sends the cancel-pause sequence first, then the job.
	if !bytes.HasSuffix(got, job) || len(got) != len("\x1b!o")+len(job) {
		t.Fatalf("sent %d bytes, want %d", len(got), len("\x1b!o")+len(job))
	}
}

type stuckPort struct{ shortPort }

func (s *stuckPort) Write([]byte) (int, error) { return 0, nil }

func TestWriteAllFailsWithoutProgress(t *testing.T) {
	p := &Printer{port: &stuckPort{}}
	if err := p.writeAllLocked([]byte("x")); err == nil {
		t.Fatal("expected an error when the port accepts nothing")
	}
}
