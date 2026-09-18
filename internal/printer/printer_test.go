package printer

import (
	"bufio"
	"io"
	"testing"
)

type idleSerial struct {
	calls int
	data  []byte
}

func (r *idleSerial) Read(p []byte) (int, error) {
	r.calls++
	n := copy(p, r.data)
	r.data = r.data[n:]
	return n, nil
}

func TestCommandResponseStopsAtFirstSerialTimeout(t *testing.T) {
	for _, data := range []string{"", "BATTERYx", "READY\n"} {
		t.Run(data, func(t *testing.T) {
			port := &idleSerial{data: []byte(data)}
			response, err := bufio.NewReader(serialResponseReader{port}).ReadString('\n')
			if response != data {
				t.Fatalf("response lost: %q", response)
			}
			if err != nil && err != io.EOF {
				t.Fatal(err)
			}
			if port.calls > 2 {
				t.Fatalf("repeated idle reads: %d", port.calls)
			}
		})
	}
}
