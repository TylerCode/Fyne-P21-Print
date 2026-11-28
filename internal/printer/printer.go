package printer

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"go.bug.st/serial"
)

var (
	ErrNotConnected = errors.New("printer not connected")
	ErrTimeout      = errors.New("operation timed out")
)

// Port is the byte stream to the printer: a serial port (RFCOMM, COM, USB)
// or a BLE GATT link. Read must return after a timeout when no data arrives.
type Port interface {
	io.ReadWriteCloser
	ResetInputBuffer() error
}

// Printer represents a connection to the Nelko P21
type Printer struct {
	port     Port
	portName string
	mac      string
	mu       sync.Mutex // serializes all port I/O
}

// NewWithPort wraps an already open link to the printer (e.g. Bluetooth LE
// from package ble). name is shown to the user; mac identifies the device.
func NewWithPort(port Port, name, mac string) *Printer {
	return &Printer{port: port, portName: name, mac: mac}
}

// Connect opens a connection to the printer on the given serial port
func Connect(portName string) (*Printer, error) {
	mode := &serial.Mode{
		BaudRate: 115200,
		DataBits: 8,
		Parity:   serial.NoParity,
		StopBits: serial.OneStopBit,
	}

	port, err := serial.Open(portName, mode)
	if err != nil {
		return nil, fmt.Errorf("failed to open port %s: %w", portName, err)
	}

	port.SetReadTimeout(3 * time.Second)

	p := &Printer{
		port:     port,
		portName: portName,
	}

	return p, nil
}

// Close closes the printer connection
func (p *Printer) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.port != nil {
		err := p.port.Close()
		p.port = nil
		return err
	}
	return nil
}

// Battery is the printer's reported charge state.
type Battery struct {
	Level    int // percent; the printer reports 99 while on USB power
	Charging bool
}

// GetBattery queries the battery level. The reply is binary:
// "BATTERY " + level (BCD, 0x99 = 99%) + charging flag + CRLF, so it is
// read by length rather than as a line (a level of 10% is a '\n' byte).
func (p *Printer) GetBattery() (Battery, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.port == nil {
		return Battery{}, ErrNotConnected
	}
	_ = p.port.ResetInputBuffer()
	if err := p.writeAllLocked([]byte("BATTERY?\r\n")); err != nil {
		return Battery{}, fmt.Errorf("write failed: %w", err)
	}

	const prefix = "BATTERY "
	resp := make([]byte, 0, len(prefix)+4)
	buf := make([]byte, 16)
	deadline := time.Now().Add(3 * time.Second)
	for len(resp) < len(prefix)+2 && time.Now().Before(deadline) {
		n, err := p.port.Read(buf) // read timeout was set in Connect
		if err != nil {
			return Battery{}, fmt.Errorf("read failed: %w", err)
		}
		if n == 0 {
			break
		}
		resp = append(resp, buf[:n]...)
	}
	return parseBattery(resp)
}

func parseBattery(resp []byte) (Battery, error) {
	const prefix = "BATTERY "
	i := bytes.Index(resp, []byte(prefix))
	if i < 0 || len(resp) < i+len(prefix)+2 {
		return Battery{}, fmt.Errorf("invalid battery response % x", resp)
	}
	level, charging := resp[i+len(prefix)], resp[i+len(prefix)+1]
	hi, lo := int(level>>4), int(level&0x0F)
	if hi > 9 || lo > 9 {
		return Battery{}, fmt.Errorf("invalid battery level 0x%02x", level)
	}
	return Battery{Level: hi*10 + lo, Charging: charging != 0}, nil
}

// ErrNoStatus means the printer did not answer the status query.
var ErrNoStatus = errors.New("printer did not report its status")

// StatusPrinting is the TSPL status bit for "printing in progress".
const StatusPrinting = 0x20

// Status asks for the printer's state with TSPL's real-time <ESC>!? query.
// The reply is one byte of flags: 0 is ready, StatusPrinting while it
// prints; other bits report problems (head or cover open, paper out, …).
func (p *Printer) Status() (byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.port == nil {
		return 0, ErrNotConnected
	}
	_ = p.port.ResetInputBuffer()
	if err := p.writeAllLocked([]byte("\x1b!?")); err != nil {
		return 0, fmt.Errorf("write failed: %w", err)
	}
	buf := make([]byte, 8)
	n, err := p.port.Read(buf) // serial: 0 bytes after the read timeout
	if errors.Is(err, ErrTimeout) || (err == nil && n == 0) {
		return 0, ErrNoStatus
	}
	if err != nil {
		return 0, fmt.Errorf("read failed: %w", err)
	}
	return buf[n-1], nil
}

// cancelPauseLocked sends the cancel-pause escape sequence. Caller must hold mu.
func (p *Printer) cancelPauseLocked() error {
	err := p.writeAllLocked([]byte("\x1b!o"))
	return err
}

// Print sends raw print data to the printer
func (p *Printer) Print(data []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.port == nil {
		return ErrNotConnected
	}

	// Cancel any pause state first
	p.cancelPauseLocked()
	time.Sleep(100 * time.Millisecond)

	// Send print data
	err := p.writeAllLocked(data)
	if err != nil {
		return fmt.Errorf("print failed: %w", err)
	}

	return nil
}

// Alive reports whether the serial device still exists. On macOS/Linux a
// Bluetooth serial node disappears when the device truly disconnects, so this
// is a reliable liveness signal that (unlike a status read) does not require
// the printer to answer queries it may not support.
func (p *Printer) Alive() bool {
	p.mu.Lock()
	port := p.port
	p.mu.Unlock()
	if port == nil {
		return false // closed
	}
	if a, ok := port.(interface{ Alive() bool }); ok {
		return a.Alive()
	}
	if p.portName == "" {
		return false
	}
	// COM ports on Windows are not filesystem paths; treat as always present.
	if strings.HasPrefix(strings.ToUpper(p.portName), "COM") || strings.HasPrefix(p.portName, `\\.\`) {
		return true
	}
	_, err := os.Stat(p.portName)
	return err == nil
}

// writeAllLocked writes all of data, continuing after partial writes: a
// serial Write may accept fewer bytes than given, and ignoring that would
// cut a print job short without an error. Caller must hold mu. (From
// allan-stampe/nelko-p21-ask-edition.)
func (p *Printer) writeAllLocked(data []byte) error {
	for len(data) > 0 {
		n, err := p.port.Write(data)
		if err != nil {
			return err
		}
		if n <= 0 || n > len(data) {
			return fmt.Errorf("serial write made no progress (%d of %d bytes)", n, len(data))
		}
		data = data[n:]
	}
	return nil
}
