// Copyright (c) 2026 Canonical Ltd
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU General Public License version 3 as
// published by the Free Software Foundation.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU General Public License for more details.
//
// You should have received a copy of the GNU General Public License
// along with this program.  If not, see <http://www.gnu.org/licenses/>.

package cli

import (
	"fmt"
	"io"
	"os"
	"os/signal"

	"golang.org/x/sys/unix"

	"github.com/holmanb/devserver/client"
	"github.com/holmanb/devserver/internals/logger"
	"github.com/holmanb/devserver/internals/ptyutil"
)

// defaultSourcePath is the positional source path default: the current
// directory.
const defaultSourcePath = "."

// debugOptions carries the terminal state for interactive sessions.
type debugOptions struct {
	stdin       io.Reader
	stdout      io.Writer
	stderr      io.Writer
	interactive bool
	terminal    bool
	width       int
	height      int
}

// sourcePath returns the positional source path, defaulting to the
// current directory.
func sourcePath(p string) string {
	if p == "" {
		return defaultSourcePath
	}
	return p
}

// applyTerminalSize detects whether stdin/stdout are TTYs, grabs the
// terminal dimensions, and puts the terminal into raw mode (restoring it
// on return is the caller's responsibility via ptyutil.Restore).
func applyTerminalSize(opts *debugOptions) (*ptyutil.State, bool, bool) {
	stdoutIsTerminal := ptyutil.IsTerminal(unix.Stdout)
	stdinIsTerminal := ptyutil.IsTerminal(unix.Stdin)

	if stdoutIsTerminal {
		width, height, err := ptyutil.GetSize(unix.Stdout)
		if err != nil {
			logger.Debugf("Cannot get terminal size: %v", err)
		} else {
			opts.width = width
			opts.height = height
		}
	}

	var oldState *ptyutil.State
	if stdoutIsTerminal && stdinIsTerminal {
		var rawErr error
		oldState, rawErr = ptyutil.MakeRaw(unix.Stdin)
		if rawErr != nil {
			logger.Debugf("Cannot change terminal to raw mode: %v", rawErr)
		}
	}

	return oldState, stdoutIsTerminal, stdinIsTerminal
}

// runDebugProcess runs an interactive job process to completion, handling
// signal forwarding and terminal restore.
func runDebugProcess(cli *client.Client, process *client.JobProcess, debugOpts *debugOptions) (*client.JobResult, error) {
	// Start the control goroutine to handle signals and window resizing.
	stopControl := make(chan struct{})
	defer close(stopControl)
	sighup := make(chan struct{})
	go jobControlHandler(process, debugOpts.terminal, stopControl, sighup)

	// Wait for the process to finish or SIGHUP.
	var result *client.JobResult
	select {
	case waitErr := <-func() chan error {
		ch := make(chan error, 1)
		go func() {
			r, err := process.Wait()
			if err != nil {
				ch <- err
				return
			}
			result = r
			ch <- nil
		}()
		return ch
	}():
		if waitErr != nil {
			return nil, waitErr
		}
	case <-sighup:
		// The \r is because we might be in raw mode, and it moves the cursor
		// back to the start of the line.
		fmt.Fprintf(os.Stderr, "SIGHUP received, exiting\r\n")
		return nil, nil
	}

	return result, nil
}

func printOutput(label, output string) {
	if output == "" {
		fmt.Fprintf(Stdout, "  %s:\n    (none)\n", label)
	} else {
		fmt.Fprintf(Stdout, "  %s:\n", label)
		for _, line := range splitLines(output) {
			fmt.Fprintf(Stdout, "    %s\n", line)
		}
	}
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	var lines []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			line := s[start:i]
			lines = append(lines, line)
			start = i + 1
		}
	}
	if start < len(s) {
		lines = append(lines, s[start:])
	}
	return lines
}

func jobControlHandler(process *client.JobProcess, terminal bool, stop <-chan struct{}, sighup chan<- struct{}) {
	ch := make(chan os.Signal, 10)
	signal.Notify(ch,
		unix.SIGWINCH, unix.SIGHUP,
		unix.SIGTERM, unix.SIGINT, unix.SIGQUIT, unix.SIGABRT,
		unix.SIGTSTP, unix.SIGTTIN, unix.SIGTTOU, unix.SIGUSR1,
		unix.SIGUSR2, unix.SIGSEGV, unix.SIGCONT)

	for {
		var sig os.Signal
		select {
		case sig = <-ch:
		case <-stop:
			return
		}

		switch sig {
		case unix.SIGWINCH:
			if !terminal {
				logger.Debugf("Received SIGWINCH but not in terminal mode, ignoring")
				break
			}
			logger.Debugf("Received '%s' signal, updating window geometry", sig)
			width, height, err := ptyutil.GetSize(unix.Stdout)
			if err != nil {
				logger.Debugf("Cannot get terminal size: %v", err)
				break
			}
			logger.Debugf("Window size is now: %dx%d", width, height)
			err = process.SendResize(width, height)
			if err != nil {
				logger.Debugf("Cannot set terminal size: %v", err)
			}
		case unix.SIGHUP:
			logger.Debugf("Received 'SIGHUP' signal, forwarding and exiting")
			err := process.SendSignal("SIGHUP")
			if err != nil {
				logger.Debugf("Cannot forward signal '%s': %v", sig, err)
			}
			close(sighup)
		case unix.SIGTERM, unix.SIGINT, unix.SIGQUIT, unix.SIGABRT,
			unix.SIGTSTP, unix.SIGTTIN, unix.SIGTTOU, unix.SIGUSR1,
			unix.SIGUSR2, unix.SIGSEGV, unix.SIGCONT:
			logger.Debugf("Received '%s' signal, forwarding to job process", sig)
			err := process.SendSignal(unix.SignalName(sig.(unix.Signal)))
			if err != nil {
				logger.Debugf("Cannot forward signal '%s': %v", sig, err)
			}
		}
	}
}
