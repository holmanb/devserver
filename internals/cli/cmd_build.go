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
	"os"
	"time"

	"github.com/canonical/go-flags"
	"golang.org/x/sys/unix"

	"github.com/holmanb/devserver/client"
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
