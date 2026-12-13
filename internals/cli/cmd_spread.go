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

const cmdTestSummary = "Run spread tests"
const cmdTestDescription = `
The test command runs spread tests, either against an uploaded source
directory or against the workspace of a completed build (--build).

If --build is given, the tests run in the build's workspace on the
server, reusing the snap it produced; no source is uploaded. Otherwise
the source directory is uploaded and the tests run against it.

Use --debug to enable interactive mode, which allows you to send input
to the test process. This allocates a pseudo-terminal and forwards
signals like Ctrl-C.
`

type cmdTest struct {
	client *client.Client

	Timeout time.Duration `long:"timeout"`
	Stream  bool          `long:"stream"`
	Debug   bool          `long:"debug"`
	Build   string        `long:"build"`

	Positional struct {
		SourcePath string `positional-arg-name:"<source-path>"`
	} `positional-args:"yes"`
}

func init() {
	AddCommand(&CmdInfo{
		Name:        "test",
		Summary:     cmdTestSummary,
		Description: cmdTestDescription,
		ArgsHelp: map[string]string{
			"--timeout": "Timeout for the test operation",
			"--stream":  "Stream test output in real-time",
			"--debug":   "Enable interactive debug mode (allocate PTY, forward stdin and signals)",
			"--build":   "Run tests against the workspace of this build (change ID) instead of uploading source",
		},
		New: func(opts *CmdOptions) flags.Commander {
			return &cmdTest{client: opts.Client}
		},
	})
}

func (cmd *cmdTest) Execute(args []string) error {
	if len(args) > 0 {
		return ErrExtraArgs
	}
	if cmd.Build != "" && cmd.Positional.SourcePath != "" {
		return fmt.Errorf("cannot specify both a source path and --build")
	}
	if cmd.Build == "" && cmd.Positional.SourcePath == "" {
		// Default to the current directory when neither is given.
		cmd.Positional.SourcePath = defaultSourcePath
	}

	opts := &client.TestOptions{
		SourcePath: cmd.Positional.SourcePath,
		BuildID:    cmd.Build,
		Timeout:    cmd.Timeout,
	}

	if cmd.Debug {
		return executeDebugTest(cmd.client, opts)
	}

	if cmd.Stream {
		opts.Stdout = Stdout
		opts.Stderr = Stderr
	}

	result, err := cmd.client.Test(opts)
	if err != nil {
		return err
	}

	printTestResult(result, cmd.Stream)
	if result.ExitCode != 0 {
		panic(&exitStatus{result.ExitCode})
	}
	return nil
}

func printTestResult(result *client.TestResult, streamed bool) {
	if streamed {
		return
	}
	fmt.Fprintf(Stdout, "\nTEST\n")
	fmt.Fprintf(Stdout, "  Exit code: %d\n", result.ExitCode)
	printOutput("Stdout", result.Stdout)
	printOutput("Stderr", result.Stderr)
}

// executeDebugTest handles the test --debug flag.
func executeDebugTest(cli *client.Client, opts *client.TestOptions) error {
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

	process, err := cli.TestInteractive(&client.TestOptions{
		SourcePath:  opts.SourcePath,
		BuildID:     opts.BuildID,
		Timeout:     opts.Timeout,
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

	if result.Test != nil {
		printTestResult(result.Test, false)
		if result.Test.ExitCode != 0 {
			panic(&exitStatus{result.Test.ExitCode})
		}
	}
	return nil
}
