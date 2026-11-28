package printer

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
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

// FindRFCOMMDevices lists available /dev/rfcomm* devices
func FindRFCOMMDevices() ([]string, error) {
	// Check for existing rfcomm devices
	out, err := exec.Command("ls", "/dev/rfcomm*").Output()
	if err != nil {
		return nil, nil // No devices found, not an error
	}

	devices := strings.Fields(string(out))
	return devices, nil
}

// ListPairedDevices returns paired Bluetooth devices (name, MAC)
func ListPairedDevices() (map[string]string, error) {
	// Use bluetoothctl to list paired devices
	out, err := exec.Command("bluetoothctl", "devices", "Paired").Output()
	if err != nil {
		return nil, fmt.Errorf("failed to list devices: %w", err)
	}

	devices := make(map[string]string)
	lines := strings.Split(string(out), "\n")
	for _, line := range lines {
		// Format: "Device XX:XX:XX:XX:XX:XX DeviceName"
		parts := strings.SplitN(strings.TrimPrefix(line, "Device "), " ", 2)
		if len(parts) == 2 {
			mac := parts[0]
			name := parts[1]
			devices[name] = mac
		}
	}

	return devices, nil
}

// ConnectRFCOMM establishes an RFCOMM connection to a Bluetooth MAC address
// Returns the device path (e.g., /dev/rfcomm0)
func ConnectRFCOMM(mac string, channel int) (string, error) {
	// Find an available rfcomm device number
	devNum := 0
	for i := 0; i < 10; i++ {
		devPath := fmt.Sprintf("/dev/rfcomm%d", i)
		// Try to use this device number
		cmd := exec.Command("rfcomm", "connect", devPath, mac, fmt.Sprintf("%d", channel))
		if err := cmd.Start(); err != nil {
			continue
		}

		// Give it a moment to connect
		time.Sleep(2 * time.Second)

		// Check if device exists now
		if _, err := exec.Command("test", "-e", devPath).Output(); err == nil {
			return devPath, nil
		}

		cmd.Process.Kill()
		devNum++
	}

	return "", errors.New("failed to establish RFCOMM connection")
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

// sendCommandLocked sends a command and optionally reads a response.
// Caller must hold mu.
func (p *Printer) sendCommandLocked(cmd string) (string, error) {
	if p.port == nil {
		return "", ErrNotConnected
	}

	// Send command with CRLF
	err := p.writeAllLocked([]byte(cmd + "\r\n"))
	if err != nil {
		return "", fmt.Errorf("write failed: %w", err)
	}

	// Read response
	reader := bufio.NewReader(serialResponseReader{p.port})
	response, err := reader.ReadString('\n')
	if err != nil && err != io.EOF {
		return "", err
	}

	return strings.TrimSpace(response), nil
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
	err := p.writeAllLocked([]byte("\x1b!o"))
	return err
}

// CheckReady checks if printer is ready
func (p *Printer) CheckReady() (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.port == nil {
		return false, ErrNotConnected
	}
	err := p.writeAllLocked([]byte("\x1b!?"))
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
	if err := p.writeAllLocked([]byte("BATTERY?\r\n")); err != nil {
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
	err := p.writeAllLocked(data)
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
	if a, ok := p.port.(interface{ Alive() bool }); ok {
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

// Serial read timeouts return (0, nil). bufio otherwise retries such reads
// up to 100 times, holding the printer mutex for minutes before printing.
// Treat one idle read as the end of this command response, preserving any
// bytes received without a newline (such as binary battery responses).
type serialResponseReader struct{ io.Reader }

func (r serialResponseReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if n == 0 && err == nil {
		return 0, io.EOF
	}
	return n, err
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
