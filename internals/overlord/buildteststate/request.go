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

package buildteststate

import (
	"fmt"
	"time"

	"github.com/holmanb/devserver/internals/overlord/state"
)

const (
	// SnapcraftTaskKind is the task kind that builds a snap with snapcraft.
	SnapcraftTaskKind = "snapcraft"
	// SpreadTaskKind is the task kind that runs spread tests.
	SpreadTaskKind = "spread"

	// maxSnapcraftRetries is the maximum number of times a failed snapcraft
	// build will be retried after running "snapcraft clean".
	maxSnapcraftRetries = 1
)

// SnapcraftArgs holds the arguments for a snapcraft request.
type SnapcraftArgs struct {
	// SourceTarball is the path to the uploaded source tarball on disk.
	SourceTarball string
	// Timeout is the optional overall timeout for the operation.
	Timeout time.Duration
	// Interactive enables interactive mode, allowing stdin to be forwarded
	// to the build process via websockets.
	Interactive bool
	// Terminal allocates a pseudo-terminal for the build process.
	// Typically set to true when Interactive is true.
	Terminal bool
	// Width is the initial terminal width (columns) for the PTY.
	Width int
	// Height is the initial terminal height (rows) for the PTY.
	Height int
}

// SpreadArgs holds the arguments for a spread request. Exactly one of
// SourceTarball or SnapcraftID must be set: a spread run either uploads
// its own source tree or runs against the workspace of a completed
// snapcraft run.
type SpreadArgs struct {
	// SourceTarball is the path to the uploaded source tarball on disk.
	// Mutually exclusive with SnapcraftID.
	SourceTarball string
	// SnapcraftID is the change ID of a completed snapcraft run whose
	// workspace the tests run in. Mutually exclusive with SourceTarball.
	SnapcraftID string
	// Timeout is the optional overall timeout for the operation.
	Timeout time.Duration
	// Interactive enables interactive mode, allowing stdin to be forwarded
	// to the test process via websockets.
	Interactive bool
	// Terminal allocates a pseudo-terminal for the test process.
	// Typically set to true when Interactive is true.
	Terminal bool
	// Width is the initial terminal width (columns) for the PTY.
	Width int
	// Height is the initial terminal height (rows) for the PTY.
	Height int
}

// snapcraftSetup is stored in the state cache to specify the args for a
// snapcraft run.
type snapcraftSetup struct {
	SourceTarball string
	Timeout       time.Duration
	RetryCount    int
	Interactive   bool
	Terminal      bool
	Width         int
	Height        int
}

// spreadSetup is stored in the state cache to specify the args for a
// spread run.
type spreadSetup struct {
	SourceTarball string
	SnapcraftID   string
	Timeout       time.Duration
	Interactive   bool
	Terminal      bool
	Width         int
	Height        int
}

// snapcraftSetupKey is used as a cache key for the snapcraft setup.
type snapcraftSetupKey struct {
	taskID string
}

// spreadSetupKey is used as a cache key for the spread setup.
type spreadSetupKey struct {
	taskID string
}

// Snapcraft creates a task that builds the source with snapcraft. The snap
// artifact remains in the change's workspace after the run completes.
func Snapcraft(st *state.State, args *SnapcraftArgs) (*state.TaskSet, error) {
	if args.SourceTarball == "" {
		return nil, fmt.Errorf("must specify source tarball path")
	}

	snapcraftTask := st.NewTask(SnapcraftTaskKind, "Build source with snapcraft")
	setup := &snapcraftSetup{
		SourceTarball: args.SourceTarball,
		Timeout:       args.Timeout,
		Interactive:   args.Interactive,
		Terminal:      args.Terminal,
		Width:         args.Width,
		Height:        args.Height,
	}
	st.Cache(snapcraftSetupKey{snapcraftTask.ID()}, setup)

	return state.NewTaskSet(snapcraftTask), nil
}

// Spread creates a task that runs spread tests, either against an uploaded
// source tree or in the workspace of a completed snapcraft run.
func Spread(st *state.State, args *SpreadArgs) (*state.TaskSet, error) {
	if (args.SourceTarball == "") == (args.SnapcraftID == "") {
		return nil, fmt.Errorf("must specify exactly one of source tarball path or snapcraft ID")
	}

	spreadTask := st.NewTask(SpreadTaskKind, "Run spread tests")
	setup := &spreadSetup{
		SourceTarball: args.SourceTarball,
		SnapcraftID:   args.SnapcraftID,
		Timeout:       args.Timeout,
		Interactive:   args.Interactive,
		Terminal:      args.Terminal,
		Width:         args.Width,
		Height:        args.Height,
	}
	st.Cache(spreadSetupKey{spreadTask.ID()}, setup)

	return state.NewTaskSet(spreadTask), nil
}
