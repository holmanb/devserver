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

const cmdSnapcraftSummary = "Build source with snapcraft"
const cmdSnapcraftDescription = `
The snapcraft command uploads the source code from the specified directory
and builds it using snapcraft. The snap artifact remains on the server in
the run's workspace; use --output to download it.

If the build fails, it is retried once after running "snapcraft clean".

Use --debug to enable interactive mode, which allows you to send input
to the snapcraft process (for example, to debug a failing build). This
allocates a pseudo-terminal and forwards signals like Ctrl-C.
`

type cmdSnapcraft struct {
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
		Name:        "snapcraft",
		Summary:     cmdSnapcraftSummary,
		Description: cmdSnapcraftDescription,
		ArgsHelp: map[string]string{
			"--timeout": "Timeout for the snapcraft operation",
			"--stream":  "Stream snapcraft output in real-time",
			"--debug":   "Enable interactive debug mode (allocate PTY, forward stdin and signals)",
			"--output":  "Download the built snap to this path after the run completes",
		},
		New: func(opts *CmdOptions) flags.Commander {
			return &cmdSnapcraft{client: opts.Client}
		},
	})
}

func (cmd *cmdSnapcraft) Execute(args []string) error {
	if len(args) > 0 {
		return ErrExtraArgs
	}

	opts := &client.SnapcraftOptions{
		SourcePath: sourcePath(cmd.Positional.SourcePath),
		Timeout:    cmd.Timeout,
	}

	if cmd.Debug {
		return executeDebugSnapcraft(cmd.client, opts, cmd.Output)
	}

	if cmd.Stream {
		opts.Stdout = Stdout
		opts.Stderr = Stderr
	}

	result, err := cmd.client.Snapcraft(opts)
	if err != nil {
		return err
	}

	if cmd.Output != "" {
		if err := downloadSnap(cmd.client, result.ID, cmd.Output); err != nil {
			return err
		}
	}

	printSnapcraftResult(result, cmd.Stream)
	if result.ExitCode != 0 {
		panic(&exitStatus{result.ExitCode})
	}
	return nil
}

// downloadSnap fetches the snap artifact of a snapcraft run to the given
// path.
func downloadSnap(cli *client.Client, snapcraftID, output string) error {
	f, err := os.Create(output)
	if err != nil {
		return fmt.Errorf("cannot create output file %q: %w", output, err)
	}
	defer f.Close()

	if err := cli.DownloadSnap(snapcraftID, f); err != nil {
		os.Remove(output)
		return fmt.Errorf("cannot download snap for snapcraft %q: %w", snapcraftID, err)
	}
	return nil
}

func printSnapcraftResult(result *client.SnapcraftResult, streamed bool) {
	if streamed {
		return
	}
	if result.Retried {
		fmt.Fprintf(Stdout, "SNAPCRAFT (retried after clean)\n")
	} else {
		fmt.Fprintf(Stdout, "SNAPCRAFT\n")
	}
	fmt.Fprintf(Stdout, "  Exit code: %d\n", result.ExitCode)
	printOutput("Stdout", result.Stdout)
	printOutput("Stderr", result.Stderr)
}

// executeDebugSnapcraft handles the snapcraft --debug flag.
func executeDebugSnapcraft(cli *client.Client, opts *client.SnapcraftOptions, output string) error {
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

	process, err := cli.SnapcraftInteractive(&client.SnapcraftOptions{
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

	if output != "" && result.Snapcraft != nil && result.Snapcraft.ExitCode == 0 {
		if err := downloadSnap(cli, result.Snapcraft.ID, output); err != nil {
			return err
		}
	}

	if result.Snapcraft != nil {
		printSnapcraftResult(result.Snapcraft, false)
		if result.Snapcraft.ExitCode != 0 {
			panic(&exitStatus{result.Snapcraft.ExitCode})
		}
	}
	return nil
}
