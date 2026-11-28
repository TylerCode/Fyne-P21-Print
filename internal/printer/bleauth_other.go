//go:build !darwin

package printer

// Only macOS has a per-app Bluetooth permission.
func bleAuthorization() BLEPermission { return BLEPermissionAllowed }
