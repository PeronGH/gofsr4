//go:build !windows

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "gofsr4 only runs on Windows (it drives the AMD ADL driver library).")
	os.Exit(1)
}
