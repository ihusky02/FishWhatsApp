//go:build linux

package main

import (
	"log"
	"syscall"
)

const prSetDumpable = 4

// hardenProcessMemory disables Linux core dumps and non-root ptrace/mem attachment for the daemon.
func hardenProcessMemory() {
	if _, _, errno := syscall.Syscall(syscall.SYS_PRCTL, prSetDumpable, 0, 0); errno != 0 {
		log.Printf("[security] prctl(PR_SET_DUMPABLE, 0) warning: %v", errno)
	}
}
