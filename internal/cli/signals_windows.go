//go:build windows

package cli

import "os"

func InterruptSignals() []os.Signal { return []os.Signal{os.Interrupt} }
