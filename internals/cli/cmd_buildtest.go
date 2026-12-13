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

const cmdBuildTestSummary = "Build source with snapcraft and run spread tests"
const cmdBuildTestDescription = `
The build-test command uploads the source code from the specified directory,
builds it using snapcraft, and runs spread tests against the build's
workspace. The output includes the stdout, stderr, and exit code from both
the build and test steps.

If the build step fails, the test step is skipped.

Use --debug to enable interactive mode, which allows you to send input
to the build and test processes (for example, to debug a failing build).
This allocates a pseudo-terminal and forwards signals like Ctrl-C.
`

type cmdBuildTest struct {
	client *client.Client

	Timeout time.Duration `long:"timeout"`
	Stream  bool          `long:"stream"`
	Debug   bool          `long:"debug"`

	Positional struct {
		SourcePath string `positional-arg-name:"<source-path>" required:"1"`
	} `positional-args:"yes"`
}

func init() {
	AddCommand(&CmdInfo{
		Name:        "build-test",
		Summary:     cmdBuildTestSummary,
		Description: cmdBuildTestDescription,
		ArgsHelp: map[string]string{
			"--timeout": "Timeout for the overall build and test operation",
			"--stream":  "Stream build and test output in real-time",
			"--debug":   "Enable interactive debug mode (allocate PTY, forward stdin and signals)",
		},
		New: func(opts *CmdOptions) flags.Commander {
			return &cmdBuildTest{client: opts.Client}
		},
	})
}

func (cmd *cmdBuildTest) Execute(args []string) error {
	if len(args) > 0 {
		return ErrExtraArgs
	}

	opts := &client.BuildTestOptions{
		SourcePath: cmd.Positional.SourcePath,
		Timeout:    cmd.Timeout,
	}

	if cmd.Debug {
		return executeDebugBuildTest(cmd.client, opts)
	}

	if cmd.Stream {
		opts.Stdout = Stdout
		opts.Stderr = Stderr
	}

	result, err := cmd.client.BuildTest(opts)
	if err != nil {
		return err
	}

	if cmd.Stream {
		// When streaming, output was already printed in real-time.
		// Just print the exit codes.
		fmt.Fprintf(Stdout, "BUILD exit code: %d\n", result.Build.ExitCode)
		if result.Test != nil {
			fmt.Fprintf(Stdout, "TEST exit code: %d\n", result.Test.ExitCode)
		}
	} else {
		printBuildResult(&result.Build, false)
		if result.Test != nil {
			printTestResult(result.Test, false)
		}
	}

	// Return exit code from the test step if present, otherwise from build.
	if result.Test != nil && result.Test.ExitCode != 0 {
		panic(&exitStatus{result.Test.ExitCode})
	}
	if result.Build.ExitCode != 0 {
		panic(&exitStatus{result.Build.ExitCode})
	}

	return nil
}

// executeDebugBuildTest handles the build-test --debug flag: it sequences
// an interactive build session and, if the build succeeds, an interactive
// test session against the build's workspace.
func executeDebugBuildTest(cli *client.Client, opts *client.BuildTestOptions) error {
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

	// Phase 1: interactive build.
	buildProcess, err := cli.BuildInteractive(&client.BuildOptions{
		SourcePath:  opts.SourcePath,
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

	buildResult, err := runDebugProcess(cli, buildProcess, debugOpts)
	if err != nil {
		return err
	}

	if buildResult.Build == nil || buildResult.Build.ExitCode != 0 {
		if buildResult.Build != nil {
			printBuildResult(buildResult.Build, false)
			panic(&exitStatus{buildResult.Build.ExitCode})
		}
		return nil
	}

	// Phase 2: interactive test against the build's workspace.
	testProcess, err := cli.TestInteractive(&client.TestOptions{
		BuildID:     buildResult.Build.ID,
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

	testResult, err := runDebugProcess(cli, testProcess, debugOpts)
	if err != nil {
		return err
	}

	if testResult.Test != nil {
		printTestResult(testResult.Test, false)
		if testResult.Test.ExitCode != 0 {
			panic(&exitStatus{testResult.Test.ExitCode})
		}
	}
	return nil
}
