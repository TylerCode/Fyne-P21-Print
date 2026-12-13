//go:build windows

package printer

import (
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// RFCOMMConnection is a compatibility type for Windows
// On Windows, we don't need to manage RFCOMM - COM ports are created automatically
type RFCOMMConnection struct {
	DevicePath string
	MAC        string
}

// ListPairedBluetoothDevices returns Bluetooth COM ports on Windows.
// Paired BT serial (SPP) devices appear as COM ports automatically. Windows
// makes two per device: an "outgoing" one (the one you print to) and an
// "incoming" one. We look up which is which, plus the device's name, from the
// registry so the list reads "Nelko P21" with only the usable port.
func ListPairedBluetoothDevices() ([]BluetoothDevice, error) {
	if devices := bluetoothSPPPorts(); len(devices) > 0 {
		return devices, nil
	}

	// Fallback: the old behavior (generic Bluetooth COM ports by driver name).
	var devices []BluetoothDevice
	btPorts, err := getBluetoothCOMPorts()
	if err == nil {
		for name, port := range btPorts {
			devices = append(devices, BluetoothDevice{
				Name: name,
				MAC:  port, // On Windows, we use COM port as identifier
			})
		}
	}

	// If no BT-specific ports found, list all COM ports
	if len(devices) == 0 {
		ports, _ := ListSerialPorts()
		for _, port := range ports {
			devices = append(devices, BluetoothDevice{
				Name: port,
				MAC:  port,
			})
		}
	}

	// Map order is random; sort so the list doesn't reshuffle on refresh.
	sort.Slice(devices, func(i, j int) bool { return devices[i].MAC < devices[j].MAC })
	return devices, nil
}

// sppServiceKey is the Serial Port Profile service class GUID Windows uses
// under Enum\BTHENUM for Bluetooth COM ports.
const sppServiceKey = "{00001101-0000-1000-8000-00805f9b34fb}"

// bluetoothSPPPorts finds outgoing Bluetooth COM ports and the paired device
// name for each. Returns nil if anything about the registry layout is off.
func bluetoothSPPPorts() []BluetoothDevice {
	root, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Enum\BTHENUM`, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer root.Close()
	services, err := root.ReadSubKeyNames(-1)
	if err != nil {
		return nil
	}

	// Ports that currently exist (Enum keeps entries for removed devices).
	present := map[string]bool{}
	if ports, err := ListSerialPorts(); err == nil {
		for _, p := range ports {
			present[strings.ToUpper(p)] = true
		}
	}

	var out []BluetoothDevice
	seen := map[string]bool{}
	for _, svc := range services {
		if !strings.HasPrefix(strings.ToLower(svc), sppServiceKey) {
			continue
		}
		svcKey, err := registry.OpenKey(root, svc, registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			continue
		}
		instances, _ := svcKey.ReadSubKeyNames(-1)
		for _, inst := range instances {
			mac := macFromInstance(inst)
			if mac == "" || mac == "000000000000" {
				continue // incoming port (no remote device address)
			}
			params, err := registry.OpenKey(svcKey, inst+`\Device Parameters`, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			port, _, err := params.GetStringValue("PortName")
			params.Close()
			port = strings.TrimSpace(port)
			if err != nil || port == "" {
				continue
			}
			up := strings.ToUpper(port)
			if (len(present) > 0 && !present[up]) || seen[up] {
				continue
			}
			seen[up] = true
			name := bluetoothDeviceName(mac)
			if name == "" {
				name = "Bluetooth " + formatMAC(mac)
			}
			out = append(out, BluetoothDevice{Name: name, MAC: port})
		}
		svcKey.Close()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// macFromInstance pulls the 12-hex-digit device address out of an instance
// key like 8&2f5d4c1&0&AABBCCDDEEFF_C00000000.
func macFromInstance(inst string) string {
	last := inst
	if i := strings.LastIndex(inst, "&"); i >= 0 {
		last = inst[i+1:]
	}
	if i := strings.Index(last, "_"); i >= 0 {
		last = last[:i]
	}
	if len(last) != 12 {
		return ""
	}
	if _, err := hex.DecodeString(last); err != nil {
		return ""
	}
	return strings.ToLower(last)
}

// bluetoothDeviceName reads the paired device's name from BTHPORT.
func bluetoothDeviceName(mac string) string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE,
		`SYSTEM\CurrentControlSet\Services\BTHPORT\Parameters\Devices\`+mac, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	raw, _, err := k.GetBinaryValue("Name")
	if err != nil {
		return ""
	}
	if i := strings.IndexByte(string(raw), 0); i >= 0 {
		raw = raw[:i]
	}
	return strings.TrimSpace(string(raw))
}

func formatMAC(mac string) string {
	var parts []string
	for i := 0; i+2 <= len(mac); i += 2 {
		parts = append(parts, strings.ToUpper(mac[i:i+2]))
	}
	return strings.Join(parts, ":")
}

// getBluetoothCOMPorts reads Bluetooth COM port mappings from registry
func getBluetoothCOMPorts() (map[string]string, error) {
	ports := make(map[string]string)

	// Try to read from SERIALCOMM registry key
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DEVICEMAP\SERIALCOMM`, registry.READ)
	if err != nil {
		return nil, err
	}
	defer key.Close()

	names, err := key.ReadValueNames(-1)
	if err != nil {
		return nil, err
	}

	for _, name := range names {
		val, _, err := key.GetStringValue(name)
		if err == nil {
			// Check if it looks like a Bluetooth port
			if strings.Contains(strings.ToLower(name), "bth") ||
				strings.Contains(strings.ToLower(name), "bluetooth") {
				ports[name] = val
			}
		}
	}

	return ports, nil
}

// CheckRFCOMMInstalled always returns nil on Windows (not needed)
func CheckRFCOMMInstalled() error {
	return nil
}

// CheckPrivilegeHelper always returns "windows" on Windows (no elevation needed for COM)
func CheckPrivilegeHelper() string {
	return "windows"
}

// EstablishRFCOMM on Windows simply returns the COM port path
// Windows handles BT SPP as regular COM ports, no special setup needed
func EstablishRFCOMM(mac string, channel int, statusCallback func(string)) (*RFCOMMConnection, error) {
	// On Windows, 'mac' is actually the COM port (e.g., "COM3")
	if statusCallback != nil {
		statusCallback(fmt.Sprintf("Using port %s...", mac))
	}

	// Verify the port exists
	comPath := mac
	if !strings.HasPrefix(strings.ToUpper(mac), "COM") {
		return nil, fmt.Errorf("invalid COM port: %s", mac)
	}

	// Pass the plain name ("COM12"). go.bug.st/serial already adds the \\.\
	// prefix that COM10+ need; adding it here too made COM10+ fail to open.

	conn := &RFCOMMConnection{
		DevicePath: comPath,
		MAC:        mac,
	}

	if statusCallback != nil {
		statusCallback(fmt.Sprintf("Ready: %s", mac))
	}

	return conn, nil
}

// Close is a no-op on Windows (COM ports don't need special cleanup)
func (c *RFCOMMConnection) Close() error {
	return nil
}

// IsDeviceReady checks if the COM port exists
func (c *RFCOMMConnection) IsDeviceReady() bool {
	if c.DevicePath == "" {
		return false
	}
	// On Windows, we can't easily check if a COM port is available
	// without trying to open it, so we just return true
	return true
}

// GetExistingRFCOMMConnections returns available COM ports on Windows
func GetExistingRFCOMMConnections() ([]string, error) {
	return ListSerialPorts()
}

// ListSerialPorts enumerates available COM ports on Windows
func ListSerialPorts() ([]string, error) {
	var ports []string

	// Read from registry
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DEVICEMAP\SERIALCOMM`, registry.READ)
	if err != nil {
		// Fallback: check common COM ports
		for i := 1; i <= 20; i++ {
			port := fmt.Sprintf("COM%d", i)
			// Try to check if port exists (this is a rough check)
			ports = append(ports, port)
		}
		return ports[:4], nil // Return first 4 as fallback
	}
	defer key.Close()

	names, err := key.ReadValueNames(-1)
	if err != nil {
		return nil, err
	}

	for _, name := range names {
		val, _, err := key.GetStringValue(name)
		if err == nil {
			ports = append(ports, val)
		}
	}

	return ports, nil
}

// FindAvailableRFCOMMDevice is not needed on Windows but provided for compatibility
func FindAvailableRFCOMMDevice() (string, int, error) {
	ports, err := ListSerialPorts()
	if err != nil || len(ports) == 0 {
		return "", -1, fmt.Errorf("no COM ports found")
	}
	return ports[0], 0, nil
}
