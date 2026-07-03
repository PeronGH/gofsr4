//go:build windows

package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
)

const usage = `gofsr4 — manage the global AMD FSR 4 (ML Redstone) DLL override

Usage:
  gofsr4 status
  gofsr4 enable <path-to-amdxcffx64.dll>
  gofsr4 disable

Options:
  -adapter <index>   AMD adapter index to operate on (default: first accessible)

The override is the driver registry value UMD\FsrOvrDLLPath, written through
the AMD Display Library (ADL) rather than by hand-editing the registry.
"disable" resets the override to the driver's default amdxcffx64.dll.

Reading/writing HKLM driver settings requires running as administrator.
`

func main() {
	adapterFlag := flag.Int("adapter", -1, "AMD adapter index (default: first accessible)")
	flag.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	flag.Parse()

	args := flag.Args()
	if len(args) == 0 {
		flag.Usage()
		os.Exit(2)
	}

	cmd := strings.ToLower(args[0])
	switch cmd {
	case "status":
		runStatus(*adapterFlag)
	case "enable":
		if len(args) < 2 || args[1] == "" {
			fmt.Fprintln(os.Stderr, "enable requires a DLL path")
			os.Exit(2)
		}
		runEnable(*adapterFlag, args[1])
	case "disable":
		runDisable(*adapterFlag)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", cmd)
		flag.Usage()
		os.Exit(2)
	}
}

func runStatus(adapter int) {
	f, err := newFSR4(adapter)
	if err != nil {
		fail(err)
	}
	defer f.close()

	st, err := f.status()
	if err != nil {
		fail(err)
	}

	fmt.Printf("Adapter:       %d - %s\n", st.Adapter.Index, st.Adapter.Name)
	fmt.Printf("Default DLL:   %s\n", st.DefaultDLL)
	fmt.Printf("Default FSR:   %s\n", st.DefaultVersion)
	if st.CurrentDLL == "" {
		fmt.Println("Override:      not set (using default)")
	} else {
		state := "active"
		if st.UsingDefault {
			state = "default (no override)"
		}
		fmt.Printf("Override DLL:  %s\n", st.CurrentDLL)
		fmt.Printf("Override FSR:  %s\n", st.CurrentVersion)
		fmt.Printf("Override:      %s\n", state)
	}
}

func runEnable(adapter int, dllPath string) {
	f, err := newFSR4(adapter)
	if err != nil {
		fail(err)
	}
	defer f.close()

	if err := f.enableOverride(dllPath); err != nil {
		fail(err)
	}

	st, err := f.status()
	if err != nil {
		fmt.Fprintf(os.Stderr, "override set, but status check failed: %v\n", err)
		return
	}
	fmt.Printf("Enabled FSR override on adapter %d (%s)\n", st.Adapter.Index, st.Adapter.Name)
	fmt.Printf("  DLL: %s\n", st.CurrentDLL)
	fmt.Printf("  FSR: %s\n", st.CurrentVersion)
}

func runDisable(adapter int) {
	f, err := newFSR4(adapter)
	if err != nil {
		fail(err)
	}
	defer f.close()

	if err := f.disableOverride(); err != nil {
		fail(err)
	}

	st, err := f.status()
	if err != nil {
		fmt.Fprintf(os.Stderr, "override reset, but status check failed: %v\n", err)
		return
	}
	fmt.Printf("Disabled FSR override on adapter %d (%s)\n", st.Adapter.Index, st.Adapter.Name)
	fmt.Printf("  DLL: %s\n", st.DefaultDLL)
	fmt.Printf("  FSR: %s\n", st.DefaultVersion)
}

func fail(err error) {
	fmt.Fprintf(os.Stderr, "error: %v\n", err)
	os.Exit(1)
}
