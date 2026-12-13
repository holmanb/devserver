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
	"time"

	"github.com/canonical/go-flags"
	"golang.org/x/sys/unix"

	"github.com/holmanb/devserver/client"
	"github.com/holmanb/devserver/internals/logger"
	"github.com/holmanb/devserver/internals/ptyutil"
)

const cmdBuildSummary = "Build source with snapcraft"
const cmdBuildDescription = `
The build command uploads the source code from the specified directory and
builds it using snapcraft. The snap artifact remains on the server in the
build's workspace; use --output to download it.

If the build fails, it is retried once after running "snapcraft clean".

Use --debug to enable interactive mode, which allows you to send input
to the build process (for example, to debug a failing build). This
allocates a pseudo-terminal and forwards signals like Ctrl-C.
`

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

// defaultSourcePath is the positional source path default: the current
// directory.
const defaultSourcePath = "."

type cmdBuild struct {
	client *client.Client

	Timeout time.Duration `long:"timeout"`
	Stream  bool          `long:"stream"`
	Debug   bool          `long:"debug"`
	Output  string        `long:"output"`

	Positional struct {
		SourcePath string `positional-arg-name:"<source-path>"`
	} `positional-args:"yes"`
}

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
		Name:        "build",
		Summary:     cmdBuildSummary,
		Description: cmdBuildDescription,
		ArgsHelp: map[string]string{
			"--timeout": "Timeout for the build operation",
			"--stream":  "Stream build output in real-time",
			"--debug":   "Enable interactive debug mode (allocate PTY, forward stdin and signals)",
			"--output":  "Download the built snap to this path after the build completes",
		},
		New: func(opts *CmdOptions) flags.Commander {
			return &cmdBuild{client: opts.Client}
		},
	})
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

// sourcePath returns the positional source path, defaulting to the
// current directory.
func sourcePath(p string) string {
	if p == "" {
		return defaultSourcePath
	}
	return p
}

func (cmd *cmdBuild) Execute(args []string) error {
	if len(args) > 0 {
		return ErrExtraArgs
	}

	opts := &client.BuildOptions{
		SourcePath: sourcePath(cmd.Positional.SourcePath),
		Timeout:    cmd.Timeout,
	}

	if cmd.Debug {
		return executeDebugBuild(cmd.client, opts, cmd.Output)
	}

	if cmd.Stream {
		opts.Stdout = Stdout
		opts.Stderr = Stderr
	}

	result, err := cmd.client.Build(opts)
	if err != nil {
		return err
	}

	if cmd.Output != "" {
		if err := downloadBuildSnap(cmd.client, result.ID, cmd.Output); err != nil {
			return err
		}
	}

	printBuildResult(result, cmd.Stream)
	if result.ExitCode != 0 {
		panic(&exitStatus{result.ExitCode})
	}
	return nil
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

// downloadBuildSnap fetches the snap artifact of a build to the given path.
func downloadBuildSnap(cli *client.Client, buildID, output string) error {
	f, err := os.Create(output)
	if err != nil {
		return fmt.Errorf("cannot create output file %q: %w", output, err)
	}
	defer f.Close()

	if err := cli.DownloadSnap(buildID, f); err != nil {
		os.Remove(output)
		return fmt.Errorf("cannot download snap for build %q: %w", buildID, err)
	}
	return nil
}

func printBuildResult(result *client.BuildResult, streamed bool) {
	if streamed {
		return
	}
	if result.Retried {
		fmt.Fprintf(Stdout, "BUILD (retried after clean)\n")
	} else {
		fmt.Fprintf(Stdout, "BUILD\n")
	}
	fmt.Fprintf(Stdout, "  Exit code: %d\n", result.ExitCode)
	printOutput("Stdout", result.Stdout)
	printOutput("Stderr", result.Stderr)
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

// executeDebugBuild handles the build --debug flag.
func executeDebugBuild(cli *client.Client, opts *client.BuildOptions, output string) error {
	debugOpts := &debugOptions{
		stdin:       Stdin,
		stdout:      Stdout,
		stderr:      Stderr,
		interactive: true,
		terminal:    true,
	}
	oldState, stdoutIsTerminal, stdinIsTerminal := applyTerminalSize(debugOpts)
	_ = stdoutIsTerminal
	_ = stdinIsTerminal
	if oldState != nil {
		defer ptyutil.Restore(unix.Stdin, oldState)
	}

	process, err := cli.BuildInteractive(&client.BuildOptions{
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

	result, err := runDebugProcess(cli, process, debugOpts)
	if err != nil {
		return err
	}

	if output != "" && result.Build != nil && result.Build.ExitCode == 0 {
		if err := downloadBuildSnap(cli, result.Build.ID, output); err != nil {
			return err
		}
	}

	if result.Build != nil {
		printBuildResult(result.Build, false)
		if result.Build.ExitCode != 0 {
			panic(&exitStatus{result.Build.ExitCode})
		}
	}
	return nil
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

// applyTerminalSize detects whether stdin/stdout are TTYs, grabs the
// terminal dimensions, and puts the terminal into raw mode (restoring it
// on return is the caller's responsibility via restoreTerminal).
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
