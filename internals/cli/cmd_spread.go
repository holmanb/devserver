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
The test command runs spread tests, in one of three modes:

- With a source path (defaulting to the current directory): the source is
  uploaded and the tests run against it.
- With --build: the source is uploaded, built with snapcraft, and the
  tests run in the fresh build's workspace. If the build fails, the tests
  are skipped and the build's exit code is returned.
- With --build-id <id>: the tests run in the workspace of an existing
  completed build on the server; no source is uploaded.

Use --debug to enable interactive mode, which allows you to send input
to the running process. This allocates a pseudo-terminal and forwards
signals like Ctrl-C.
`

type cmdTest struct {
	client *client.Client

	Timeout time.Duration `long:"timeout"`
	Stream  bool          `long:"stream"`
	Debug   bool          `long:"debug"`
	Build   bool          `long:"build"`
	BuildID string        `long:"build-id"`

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
			"--timeout":  "Timeout for the test operation (applies to each phase when building)",
			"--stream":   "Stream test output in real-time",
			"--debug":    "Enable interactive debug mode (allocate PTY, forward stdin and signals)",
			"--build":    "Build the source with snapcraft first, then run tests in the build's workspace",
			"--build-id": "Run tests against the workspace of this build (change ID) instead of uploading source",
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
	if cmd.Build && cmd.BuildID != "" {
		return fmt.Errorf("cannot specify both --build and --build-id")
	}
	if cmd.BuildID != "" && cmd.Positional.SourcePath != "" {
		return fmt.Errorf("cannot specify both a source path and --build-id")
	}

	// Default the source path to the current directory only when no build
	// is referenced; with --build-id the source comes from the build's
	// workspace on the server.
	sourcePath := cmd.Positional.SourcePath
	if sourcePath == "" && cmd.BuildID == "" {
		sourcePath = defaultSourcePath
	}

	if cmd.Debug {
		return executeDebugTest(cmd.client, sourcePath, cmd.Build, cmd.BuildID, cmd.Timeout)
	}

	// --build: upload, build, then test in the fresh build's workspace.
	if cmd.Build {
		return executeBuildAndTest(cmd.client, sourcePath, cmd.Timeout, cmd.Stream)
	}

	opts := &client.TestOptions{
		SourcePath: sourcePath,
		BuildID:    cmd.BuildID,
		Timeout:    cmd.Timeout,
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

// executeBuildAndTest chains the build and test primitives: upload and
// build the source, then run tests in the fresh build's workspace.
func executeBuildAndTest(cli *client.Client, sourcePath string, timeout time.Duration, stream bool) error {
	buildOpts := &client.BuildOptions{
		SourcePath: sourcePath,
		Timeout:    timeout,
	}
	if stream {
		buildOpts.Stdout = Stdout
		buildOpts.Stderr = Stderr
	}

	buildResult, buildChangeID, err := cli.BuildWithChangeID(buildOpts)
	if err != nil {
		return err
	}

	// If the build failed, skip the tests and return the build's exit code.
	if buildResult.ExitCode != 0 {
		printBuildResult(buildResult, stream)
		panic(&exitStatus{buildResult.ExitCode})
	}

	testOpts := &client.TestOptions{
		BuildID: buildChangeID,
		Timeout: timeout,
	}
	if stream {
		testOpts.Stdout = Stdout
		testOpts.Stderr = Stderr
	}

	testResult, err := cli.Test(testOpts)
	if err != nil {
		return err
	}

	if stream {
		// When streaming, output was already printed in real-time.
		// Just print the exit codes.
		fmt.Fprintf(Stdout, "BUILD exit code: %d\n", buildResult.ExitCode)
		fmt.Fprintf(Stdout, "TEST exit code: %d\n", testResult.ExitCode)
	} else {
		printBuildResult(buildResult, false)
		printTestResult(testResult, false)
	}

	if testResult.ExitCode != 0 {
		panic(&exitStatus{testResult.ExitCode})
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

// executeDebugTest handles the test --debug flag. In --build mode it
// sequences an interactive build session and, if the build succeeds, an
// interactive test session against the build's workspace.
func executeDebugTest(cli *client.Client, sourcePath string, build bool, buildID string, timeout time.Duration) error {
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

	if build {
		// Phase 1: interactive build.
		buildProcess, err := cli.BuildInteractive(&client.BuildOptions{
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

	process, err := cli.TestInteractive(&client.TestOptions{
		SourcePath:  sourcePath,
		BuildID:     buildID,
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

	if result.Test != nil {
		printTestResult(result.Test, false)
		if result.Test.ExitCode != 0 {
			panic(&exitStatus{result.Test.ExitCode})
		}
	}
	return nil
}
