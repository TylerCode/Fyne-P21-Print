//go:build darwin

// Package selfspawn lets the command-line mode use Bluetooth on macOS.
//
// macOS attributes privacy permissions (Bluetooth) to the "responsible"
// app. For a program started from Terminal that is Terminal, which has no
// Bluetooth usage description, so macOS kills the program when it touches
// Bluetooth. Relaunching itself with responsibility disclaimed makes the
// program its own responsible app: macOS then uses this app bundle's
// Info.plist and its own Bluetooth permission (asking once, like the GUI).
package selfspawn

/*
#include <spawn.h>
#include <stdlib.h>
#include <sys/wait.h>

// Private but long-standing libsystem function (macOS 10.14+), also used by
// other tools for the same purpose.
extern int responsibility_spawnattrs_setdisclaim(posix_spawnattr_t *attrs, int disclaim);
extern char **environ;

// spawnDisclaimed runs path with argv, inheriting stdin/stdout/stderr, and
// returns its exit status (or -1 and errno-style codes on failure).
static int spawnDisclaimed(const char *path, char *const argv[], int *status) {
	posix_spawnattr_t attr;
	int err = posix_spawnattr_init(&attr);
	if (err) return err;
	err = responsibility_spawnattrs_setdisclaim(&attr, 1);
	if (err) { posix_spawnattr_destroy(&attr); return err; }
	pid_t pid;
	err = posix_spawn(&pid, path, NULL, &attr, argv, environ);
	posix_spawnattr_destroy(&attr);
	if (err) return err;
	while (waitpid(pid, status, 0) < 0) {}
	return 0;
}

static int exitCode(int status) {
	if (WIFEXITED(status)) return WEXITSTATUS(status);
	return 128 + WTERMSIG(status);
}
*/
import "C"

import (
	"fmt"
	"os"
	"unsafe"
)

// marker is set in the relaunched process so it doesn't relaunch again.
const marker = "NELKO_PRINT_DISCLAIMED"

// Needed reports whether this process should relaunch itself before using
// Bluetooth: true on macOS unless it already did.
func Needed() bool { return os.Getenv(marker) == "" }

// Run relaunches this executable with the same arguments as its own
// responsible process, waits for it and returns its exit code.
func Run() (int, error) {
	exe, err := os.Executable()
	if err != nil {
		return 1, err
	}
	if err := os.Setenv(marker, "1"); err != nil {
		return 1, err
	}
	cPath := C.CString(exe)
	defer C.free(unsafe.Pointer(cPath))
	argv := make([]*C.char, len(os.Args)+1)
	for i, a := range os.Args {
		argv[i] = C.CString(a)
		defer C.free(unsafe.Pointer(argv[i]))
	}
	var status C.int
	if rc := C.spawnDisclaimed(cPath, (**C.char)(unsafe.Pointer(&argv[0])), &status); rc != 0 {
		return 1, fmt.Errorf("could not relaunch for Bluetooth access (error %d)", int(rc))
	}
	return int(C.exitCode(status)), nil
}
