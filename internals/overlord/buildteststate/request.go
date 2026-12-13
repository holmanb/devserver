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
	// BuildTaskKind is the task kind that builds a snap with snapcraft.
	BuildTaskKind = "build"
	// TestTaskKind is the task kind that runs spread tests.
	TestTaskKind = "test"

	// maxBuildRetries is the maximum number of times a failed snapcraft
	// build will be retried after running "snapcraft clean".
	maxBuildRetries = 1
)

// BuildArgs holds the arguments for a build request.
type BuildArgs struct {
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

// TestArgs holds the arguments for a test request. Exactly one of
// SourceTarball or BuildID must be set: a test either uploads its own
// source tree or runs against the workspace of a completed build.
type TestArgs struct {
	// SourceTarball is the path to the uploaded source tarball on disk.
	// Mutually exclusive with BuildID.
	SourceTarball string
	// BuildID is the change ID of a completed build whose workspace the
	// tests run in. Mutually exclusive with SourceTarball.
	BuildID string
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

// buildSetup is stored in the state cache to specify the args for a build.
type buildSetup struct {
	SourceTarball string
	Timeout       time.Duration
	RetryCount    int
	Interactive   bool
	Terminal      bool
	Width         int
	Height        int
}

// testSetup is stored in the state cache to specify the args for a test.
type testSetup struct {
	SourceTarball string
	BuildID       string
	Timeout       time.Duration
	Interactive   bool
	Terminal      bool
	Width         int
	Height        int
}

// buildSetupKey is used as a cache key for the build setup.
type buildSetupKey struct {
	taskID string
}

// testSetupKey is used as a cache key for the test setup.
type testSetupKey struct {
	taskID string
}

// Build creates a task that builds the source with snapcraft. The snap
// artifact remains in the change's workspace after the build completes.
func Build(st *state.State, args *BuildArgs) (*state.TaskSet, error) {
	if args.SourceTarball == "" {
		return nil, fmt.Errorf("must specify source tarball path")
	}

	buildTask := st.NewTask(BuildTaskKind, "Build source with snapcraft")
	setup := &buildSetup{
		SourceTarball: args.SourceTarball,
		Timeout:       args.Timeout,
		Interactive:   args.Interactive,
		Terminal:      args.Terminal,
		Width:         args.Width,
		Height:        args.Height,
	}
	st.Cache(buildSetupKey{buildTask.ID()}, setup)

	return state.NewTaskSet(buildTask), nil
}

// Test creates a task that runs spread tests, either against an uploaded
// source tree or in the workspace of a completed build.
func Test(st *state.State, args *TestArgs) (*state.TaskSet, error) {
	if (args.SourceTarball == "") == (args.BuildID == "") {
		return nil, fmt.Errorf("must specify exactly one of source tarball path or build ID")
	}

	testTask := st.NewTask(TestTaskKind, "Run spread tests")
	setup := &testSetup{
		SourceTarball: args.SourceTarball,
		BuildID:       args.BuildID,
		Timeout:       args.Timeout,
		Interactive:   args.Interactive,
		Terminal:      args.Terminal,
		Width:         args.Width,
		Height:        args.Height,
	}
	st.Cache(testSetupKey{testTask.ID()}, setup)

	return state.NewTaskSet(testTask), nil
}
