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
	"time"

	"github.com/canonical/go-flags"
	"golang.org/x/sys/unix"

	"github.com/holmanb/devserver/client"
	"github.com/holmanb/devserver/internals/ptyutil"
)

const cmdSpreadSummary = "Run spread tests"
const cmdSpreadDescription = `
The spread command runs spread tests, in one of three modes:

- With a source path (defaulting to the current directory): the source is
  uploaded and the tests run against it.
- With --snapcraft: the source is uploaded, built with snapcraft, and the
  tests run in the fresh run's workspace. If the build fails, the tests
  are skipped and the build's exit code is returned.
- With --snapcraft-id <id>: the tests run in the workspace of an existing
  completed snapcraft run on the server; no source is uploaded.

Use --debug to enable interactive mode, which allows you to send input
to the running process. This allocates a pseudo-terminal and forwards
signals like Ctrl-C.
`

type cmdSpread struct {
	client *client.Client

	Timeout     time.Duration `long:"timeout"`
	Stream      bool          `long:"stream"`
	Debug       bool          `long:"debug"`
	Snapcraft   bool          `long:"snapcraft"`
	SnapcraftID string        `long:"snapcraft-id"`

	Positional struct {
		SourcePath string `positional-arg-name:"<source-path>"`
	} `positional-args:"yes"`
}

func init() {
	AddCommand(&CmdInfo{
		Name:        "spread",
		Summary:     cmdSpreadSummary,
		Description: cmdSpreadDescription,
		ArgsHelp: map[string]string{
			"--timeout":      "Timeout for the spread operation (applies to each phase when building)",
			"--stream":       "Stream spread output in real-time",
			"--debug":        "Enable interactive debug mode (allocate PTY, forward stdin and signals)",
			"--snapcraft":    "Build the source with snapcraft first, then run tests in the run's workspace",
			"--snapcraft-id": "Run tests against the workspace of this snapcraft run (change ID) instead of uploading source",
		},
		New: func(opts *CmdOptions) flags.Commander {
			return &cmdSpread{client: opts.Client}
		},
	})
}

func (cmd *cmdSpread) Execute(args []string) error {
	if len(args) > 0 {
		return ErrExtraArgs
	}
	if cmd.Snapcraft && cmd.SnapcraftID != "" {
		return fmt.Errorf("cannot specify both --snapcraft and --snapcraft-id")
	}
	if cmd.SnapcraftID != "" && cmd.Positional.SourcePath != "" {
		return fmt.Errorf("cannot specify both a source path and --snapcraft-id")
	}

	// Default the source path to the current directory only when no
	// snapcraft run is referenced; with --snapcraft-id the source comes
	// from that run's workspace on the server.
	sourcePath := cmd.Positional.SourcePath
	if sourcePath == "" && cmd.SnapcraftID == "" {
		sourcePath = defaultSourcePath
	}

	if cmd.Debug {
		return executeDebugSpread(cmd.client, sourcePath, cmd.Snapcraft, cmd.SnapcraftID, cmd.Timeout)
	}

	// --snapcraft: upload, build, then test in the fresh run's workspace.
	if cmd.Snapcraft {
		return executeSnapcraftAndSpread(cmd.client, sourcePath, cmd.Timeout, cmd.Stream)
	}

	opts := &client.SpreadOptions{
		SourcePath:  sourcePath,
		SnapcraftID: cmd.SnapcraftID,
		Timeout:     cmd.Timeout,
	}
	if cmd.Stream {
		opts.Stdout = Stdout
		opts.Stderr = Stderr
	}

	result, err := cmd.client.Spread(opts)
	if err != nil {
		return err
	}

	printSpreadResult(result, cmd.Stream)
	if result.ExitCode != 0 {
		panic(&exitStatus{result.ExitCode})
	}
	return nil
}

// executeSnapcraftAndSpread chains the snapcraft and spread primitives:
// upload and build the source, then run tests in the fresh run's
// workspace.
func executeSnapcraftAndSpread(cli *client.Client, sourcePath string, timeout time.Duration, stream bool) error {
	snapcraftOpts := &client.SnapcraftOptions{
		SourcePath: sourcePath,
		Timeout:    timeout,
	}
	if stream {
		snapcraftOpts.Stdout = Stdout
		snapcraftOpts.Stderr = Stderr
	}

	snapcraftResult, snapcraftChangeID, err := cli.SnapcraftWithChangeID(snapcraftOpts)
	if err != nil {
		return err
	}

	// If the build failed, skip the tests and return the build's exit code.
	if snapcraftResult.ExitCode != 0 {
		printSnapcraftResult(snapcraftResult, stream)
		panic(&exitStatus{snapcraftResult.ExitCode})
	}

	spreadOpts := &client.SpreadOptions{
		SnapcraftID: snapcraftChangeID,
		Timeout:     timeout,
	}
	if stream {
		spreadOpts.Stdout = Stdout
		spreadOpts.Stderr = Stderr
	}

	spreadResult, err := cli.Spread(spreadOpts)
	if err != nil {
		return err
	}

	if stream {
		// When streaming, output was already printed in real-time.
		// Just print the exit codes.
		fmt.Fprintf(Stdout, "SNAPCRAFT exit code: %d\n", snapcraftResult.ExitCode)
		fmt.Fprintf(Stdout, "SPREAD exit code: %d\n", spreadResult.ExitCode)
	} else {
		printSnapcraftResult(snapcraftResult, false)
		printSpreadResult(spreadResult, false)
	}

	if spreadResult.ExitCode != 0 {
		panic(&exitStatus{spreadResult.ExitCode})
	}
	return nil
}

func printSpreadResult(result *client.SpreadResult, streamed bool) {
	if streamed {
		return
	}
	fmt.Fprintf(Stdout, "\nSPREAD\n")
	fmt.Fprintf(Stdout, "  Exit code: %d\n", result.ExitCode)
	printOutput("Stdout", result.Stdout)
	printOutput("Stderr", result.Stderr)
}

// executeDebugSpread handles the spread --debug flag. In --snapcraft mode
// it sequences an interactive snapcraft session and, if the build
// succeeds, an interactive spread session against the run's workspace.
func executeDebugSpread(cli *client.Client, sourcePath string, snapcraft bool, snapcraftID string, timeout time.Duration) error {
	debugOpts := &debugOptions{
		stdin:       Stdin,
		stdout:      Stdout,
		stderr:      Stderr,
		interactive: true,
		terminal:    true,
	}
	oldState, _, _ := applyTerminalSize(debugOpts)
	if oldState != nil {
		defer ptyutil.Restore(unix.Stdin, oldState)
	}

	if snapcraft {
		// Phase 1: interactive snapcraft.
		snapcraftProcess, err := cli.SnapcraftInteractive(&client.SnapcraftOptions{
			SourcePath:  sourcePath,
			Timeout:     timeout,
			Stdin:       debugOpts.stdin,
			Stdout:      debugOpts.stdout,
			Stderr:      debugOpts.stderr,
			Interactive: true,
			Terminal:    true,
			Width:       debugOpts.width,
			Height:      debugOpts.height,
		})
		if err != nil {
			return err
		}

		snapcraftResult, err := runDebugProcess(cli, snapcraftProcess, debugOpts)
		if err != nil {
			return err
		}

		if snapcraftResult.Snapcraft == nil || snapcraftResult.Snapcraft.ExitCode != 0 {
			if snapcraftResult.Snapcraft != nil {
				printSnapcraftResult(snapcraftResult.Snapcraft, false)
				panic(&exitStatus{snapcraftResult.Snapcraft.ExitCode})
			}
			return nil
		}

		// Phase 2: interactive spread against the run's workspace.
		spreadProcess, err := cli.SpreadInteractive(&client.SpreadOptions{
			SnapcraftID: snapcraftResult.Snapcraft.ID,
			Timeout:     timeout,
			Stdin:       debugOpts.stdin,
			Stdout:      debugOpts.stdout,
			Stderr:      debugOpts.stderr,
			Interactive: true,
			Terminal:    true,
			Width:       debugOpts.width,
			Height:      debugOpts.height,
		})
		if err != nil {
			return err
		}

		spreadResult, err := runDebugProcess(cli, spreadProcess, debugOpts)
		if err != nil {
			return err
		}

		if spreadResult.Spread != nil {
			printSpreadResult(spreadResult.Spread, false)
			if spreadResult.Spread.ExitCode != 0 {
				panic(&exitStatus{spreadResult.Spread.ExitCode})
			}
		}
		return nil
	}

	process, err := cli.SpreadInteractive(&client.SpreadOptions{
		SourcePath:  sourcePath,
		SnapcraftID: snapcraftID,
		Timeout:     timeout,
		Stdin:       debugOpts.stdin,
		Stdout:      debugOpts.stdout,
		Stderr:      debugOpts.stderr,
		Interactive: true,
		Terminal:    true,
		Width:       debugOpts.width,
		Height:      debugOpts.height,
	})
	if err != nil {
		return err
	}

	result, err := runDebugProcess(cli, process, debugOpts)
	if err != nil {
		return err
	}

	if result.Spread != nil {
		printSpreadResult(result.Spread, false)
		if result.Spread.ExitCode != 0 {
			panic(&exitStatus{result.Spread.ExitCode})
		}
	}
	return nil
}
