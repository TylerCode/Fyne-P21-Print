package printer

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"go.bug.st/serial"
)

var (
	ErrNotConnected = errors.New("printer not connected")
	ErrTimeout      = errors.New("operation timed out")
)

// Printer represents a connection to the Nelko P21
type Printer struct {
	port     serial.Port
	portName string
	mac      string
	mu       sync.Mutex // serializes all port I/O
}

// FindRFCOMMDevices lists existing /dev/rfcomm* devices (Linux; empty elsewhere).
// (The old version ran `ls /dev/rfcomm*` without a shell, so the * was never
// expanded and it always came back empty.)
func FindRFCOMMDevices() ([]string, error) {
	return filepath.Glob("/dev/rfcomm*")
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

// sendCommandLocked sends a command and optionally reads a response.
// Caller must hold mu.
func (p *Printer) sendCommandLocked(cmd string) (string, error) {
	if p.port == nil {
		return "", ErrNotConnected
	}

	// Send command with CRLF
	_, err := p.port.Write([]byte(cmd + "\r\n"))
	if err != nil {
		return "", fmt.Errorf("write failed: %w", err)
	}

	// Read response
	reader := bufio.NewReader(p.port)
	response, err := reader.ReadString('\n')
	if err != nil {
		return "", nil // Some commands don't respond
	}

	return strings.TrimSpace(response), nil
}

// GetBattery queries the battery level (percent).
func (p *Printer) GetBattery() (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.port == nil {
		return 0, ErrNotConnected
	}
	return p.batteryLocked()
}

// PollBattery is GetBattery for background checks: if the port is busy (a
// print is being sent) it returns busy=true immediately instead of waiting.
func (p *Printer) PollBattery() (level int, busy bool, err error) {
	if !p.mu.TryLock() {
		return 0, true, nil
	}
	defer p.mu.Unlock()
	if p.port == nil {
		return 0, false, ErrNotConnected
	}
	level, err = p.batteryLocked()
	return level, false, err
}

// batteryLocked asks "BATTERY?" and reads the raw reply: the text BATTERY
// followed by a byte holding the percentage. The reply is read as raw bytes
// (the old code read up to a newline, which broke at exactly 10%, because
// 10 is the newline byte). Caller must hold mu.
func (p *Printer) batteryLocked() (int, error) {
	resp, err := p.queryLocked("BATTERY?\r\n", "BATTERY", 1)
	if err != nil {
		return 0, err
	}
	return int(resp[0]), nil
}

// queryLocked sends cmd, then reads until prefix plus `need` more bytes have
// arrived, returning the bytes after prefix. Caller must hold mu.
func (p *Printer) queryLocked(cmd, prefix string, need int) ([]byte, error) {
	_ = p.port.ResetInputBuffer()
	if _, err := p.port.Write([]byte(cmd)); err != nil {
		return nil, fmt.Errorf("write failed: %w", err)
	}
	var got []byte
	buf := make([]byte, 64)
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		n, err := p.port.Read(buf) // read timeout was set in Connect
		if err != nil {
			return nil, fmt.Errorf("read failed: %w", err)
		}
		if n == 0 {
			break // timed out with nothing more coming
		}
		got = append(got, buf[:n]...)
		if i := bytes.Index(got, []byte(prefix)); i >= 0 && len(got) >= i+len(prefix)+need {
			return got[i+len(prefix):], nil
		}
	}
	return nil, errors.New("no response from printer (powered off or out of range?)")
}

// GetConfig queries printer configuration
func (p *Printer) GetConfig() (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.sendCommandLocked("CONFIG?")
}

// CancelPause sends escape sequence to cancel pause status
func (p *Printer) CancelPause() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.port == nil {
		return ErrNotConnected
	}
	return p.cancelPauseLocked()
}

// cancelPauseLocked sends the cancel-pause escape sequence. Caller must hold mu.
func (p *Printer) cancelPauseLocked() error {
	_, err := p.port.Write([]byte("\x1b!o"))
	return err
}

// CheckReady checks if printer is ready
func (p *Printer) CheckReady() (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.port == nil {
		return false, ErrNotConnected
	}
	_, err := p.port.Write([]byte("\x1b!?"))
	if err != nil {
		return false, err
	}
	// Read response
	buf := make([]byte, 32)
	_, err = p.port.Read(buf)
	return err == nil, err
}

// Ping checks the printer is alive by sending a status query and waiting for
// a response. A bare Write always "succeeds" over an open serial port even if
// the device is off, so reading back is the only reliable liveness signal.
func (p *Printer) Ping() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.port == nil {
		return ErrNotConnected
	}
	_ = p.port.ResetInputBuffer()
	if _, err := p.port.Write([]byte("BATTERY?\r\n")); err != nil {
		return fmt.Errorf("write failed: %w", err)
	}
	buf := make([]byte, 32)
	n, err := p.port.Read(buf) // read timeout was set in Connect
	if err != nil {
		return fmt.Errorf("read failed: %w", err)
	}
	if n == 0 {
		return errors.New("no response from device (powered off or out of range)")
	}
	return nil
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
	_, err := p.port.Write(data)
	if err != nil {
		return fmt.Errorf("print failed: %w", err)
	}

	return nil
}

// PortName returns the current port name
func (p *Printer) PortName() string {
	return p.portName
}

// Alive reports whether the serial device still exists. On macOS/Linux a
// Bluetooth serial node disappears when the device truly disconnects, so this
// is a reliable liveness signal that (unlike a status read) does not require
// the printer to answer queries it may not support.
func (p *Printer) Alive() bool {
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
