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

package buildteststate_test

import (
	"context"
	"os"
	"path/filepath"
	"time"

	. "gopkg.in/check.v1"

	"github.com/holmanb/devserver/internals/overlord/buildteststate"
	"github.com/holmanb/devserver/internals/overlord/state"
)

type managerSuite struct{}

var _ = Suite(&managerSuite{})

func (s *managerSuite) TestNewManager(c *C) {
	st := state.New(nil)
	runner := state.NewTaskRunner(st)
	buildTestDir := c.MkDir()
	_ = buildteststate.NewManager(buildTestDir, runner)
}

func (s *managerSuite) TestRetentionFromEnv(c *C) {
	restore := func() {}
	if old, ok := os.LookupEnv("DEVSERVER_RETENTION"); ok {
		restore = func() { os.Setenv("DEVSERVER_RETENTION", old) }
	} else {
		restore = func() { os.Unsetenv("DEVSERVER_RETENTION") }
	}
	defer restore()

	// Unset yields the default.
	os.Unsetenv("DEVSERVER_RETENTION")
	d, err := buildteststate.RetentionFromEnv()
	c.Assert(err, IsNil)
	c.Check(d, Equals, buildteststate.DefaultRetention)

	// A valid duration parses.
	os.Setenv("DEVSERVER_RETENTION", "48h")
	d, err = buildteststate.RetentionFromEnv()
	c.Assert(err, IsNil)
	c.Check(d, Equals, 48*time.Hour)

	// Zero disables sweeping.
	os.Setenv("DEVSERVER_RETENTION", "0")
	d, err = buildteststate.RetentionFromEnv()
	c.Assert(err, IsNil)
	c.Check(d, Equals, time.Duration(0))

	// Invalid values error.
	os.Setenv("DEVSERVER_RETENTION", "not-a-duration")
	_, err = buildteststate.RetentionFromEnv()
	c.Check(err, NotNil)

	os.Setenv("DEVSERVER_RETENTION", "-1h")
	_, err = buildteststate.RetentionFromEnv()
	c.Check(err, NotNil)
}

func (s *managerSuite) TestSweepExpiredWorkspaces(c *C) {
	st := state.New(nil)
	runner := state.NewTaskRunner(st)
	buildTestDir := c.MkDir()
	mgr := buildteststate.NewManager(buildTestDir, runner)
	mgr.Retention = time.Hour

	jobsDir := filepath.Join(buildTestDir, "build-test")
	err := os.MkdirAll(jobsDir, 0o755)
	c.Assert(err, IsNil)

	// An expired workspace (mtime older than the cutoff).
	expired := filepath.Join(jobsDir, "1")
	err = os.MkdirAll(expired, 0o755)
	c.Assert(err, IsNil)
	old := time.Now().Add(-2 * time.Hour)
	err = os.Chtimes(expired, old, old)
	c.Assert(err, IsNil)

	// A fresh workspace (kept).
	fresh := filepath.Join(jobsDir, "2")
	err = os.MkdirAll(fresh, 0o755)
	c.Assert(err, IsNil)

	// A stale file (not a directory; kept).
	staleFile := filepath.Join(jobsDir, "3.txt")
	err = os.WriteFile(staleFile, []byte("x"), 0o644)
	c.Assert(err, IsNil)

	err = mgr.Ensure()
	c.Assert(err, IsNil)

	// The expired workspace is gone; the rest remain.
	_, err = os.Stat(expired)
	c.Check(os.IsNotExist(err), Equals, true)
	_, err = os.Stat(fresh)
	c.Check(err, IsNil)
	_, err = os.Stat(staleFile)
	c.Check(err, IsNil)
}

func (s *managerSuite) TestSweepDisabled(c *C) {
	st := state.New(nil)
	runner := state.NewTaskRunner(st)
	buildTestDir := c.MkDir()
	mgr := buildteststate.NewManager(buildTestDir, runner)
	mgr.Retention = 0 // keep forever

	jobsDir := filepath.Join(buildTestDir, "build-test")
	err := os.MkdirAll(jobsDir, 0o755)
	c.Assert(err, IsNil)

	expired := filepath.Join(jobsDir, "1")
	err = os.MkdirAll(expired, 0o755)
	c.Assert(err, IsNil)
	old := time.Now().Add(-365 * 24 * time.Hour)
	err = os.Chtimes(expired, old, old)
	c.Assert(err, IsNil)

	err = mgr.Ensure()
	c.Assert(err, IsNil)

	// Retention disabled: nothing is swept.
	_, err = os.Stat(expired)
	c.Check(err, IsNil)
}

func (s *managerSuite) TestSweepRateLimited(c *C) {
	st := state.New(nil)
	runner := state.NewTaskRunner(st)
	buildTestDir := c.MkDir()
	mgr := buildteststate.NewManager(buildTestDir, runner)
	mgr.Retention = time.Hour

	jobsDir := filepath.Join(buildTestDir, "build-test")
	err := os.MkdirAll(jobsDir, 0o755)
	c.Assert(err, IsNil)

	// An expired workspace.
	expired := filepath.Join(jobsDir, "1")
	err = os.MkdirAll(expired, 0o755)
	c.Assert(err, IsNil)
	old := time.Now().Add(-2 * time.Hour)
	err = os.Chtimes(expired, old, old)
	c.Assert(err, IsNil)

	// First Ensure sweeps it.
	err = mgr.Ensure()
	c.Assert(err, IsNil)
	_, err = os.Stat(expired)
	c.Check(os.IsNotExist(err), Equals, true)

	// Recreate it; the second Ensure within the sweep interval is a
	// no-op (rate-limited), so it survives.
	err = os.MkdirAll(expired, 0o755)
	c.Assert(err, IsNil)
	err = os.Chtimes(expired, old, old)
	c.Assert(err, IsNil)

	err = mgr.Ensure()
	c.Assert(err, IsNil)
	_, err = os.Stat(expired)
	c.Check(err, IsNil)
}

func (s *managerSuite) TestBuildValidation(c *C) {
	st := state.New(nil)
	runner := state.NewTaskRunner(st)
	buildTestDir := c.MkDir()
	_ = buildteststate.NewManager(buildTestDir, runner)

	st.Lock()
	defer st.Unlock()

	args := &buildteststate.BuildArgs{
		SourceTarball: "",
	}
	ts, err := buildteststate.Build(st, args)
	c.Assert(err, ErrorMatches, "must specify source tarball path")
	c.Assert(ts, IsNil)

	// Test validation: exactly one of source tarball or build ID.
	ts, err = buildteststate.Test(st, &buildteststate.TestArgs{})
	c.Assert(err, ErrorMatches, "must specify exactly one of source tarball path or build ID")
	c.Assert(ts, IsNil)

	ts, err = buildteststate.Test(st, &buildteststate.TestArgs{SourceTarball: "/a.tar.gz", BuildID: "1"})
	c.Assert(err, ErrorMatches, "must specify exactly one of source tarball path or build ID")
	c.Assert(ts, IsNil)
}

func (s *managerSuite) TestBuildCreatesTask(c *C) {
	st := state.New(nil)
	runner := state.NewTaskRunner(st)
	buildTestDir := c.MkDir()
	_ = buildteststate.NewManager(buildTestDir, runner)

	st.Lock()
	defer st.Unlock()

	args := &buildteststate.BuildArgs{
		SourceTarball: "/some/path.tar.gz",
	}
	ts, err := buildteststate.Build(st, args)
	c.Assert(err, IsNil)
	c.Assert(ts, NotNil)

	// Verify the task set has a single build task.
	tasks := ts.Tasks()
	c.Assert(tasks, HasLen, 1)
	buildTask := tasks[0]
	c.Check(buildTask.Kind(), Equals, buildteststate.BuildTaskKind)

	// Verify setup is cached.
	setupObj := st.Cached(buildteststate.NewBuildSetupKey(buildTask.ID()))
	c.Assert(setupObj, NotNil)

	// Test creates a single test task with its own setup.
	ts, err = buildteststate.Test(st, &buildteststate.TestArgs{BuildID: "1"})
	c.Assert(err, IsNil)
	tasks = ts.Tasks()
	c.Assert(tasks, HasLen, 1)
	testTask := tasks[0]
	c.Check(testTask.Kind(), Equals, buildteststate.TestTaskKind)
	testSetupObj := st.Cached(buildteststate.NewTestSetupKey(testTask.ID()))
	c.Assert(testSetupObj, NotNil)
}

func (s *managerSuite) TestTempDir(c *C) {
	buildTestDir := "/var/lib/devserver"
	st := state.New(nil)
	runner := state.NewTaskRunner(st)
	mgr := buildteststate.NewManager(buildTestDir, runner)

	expected := filepath.Join(buildTestDir, "build-test", "1")
	c.Check(mgr.TempDir("1"), Equals, expected)
}

func (s *managerSuite) TestRegisterExecution(c *C) {
	st := state.New(nil)
	runner := state.NewTaskRunner(st)
	buildTestDir := c.MkDir()
	mgr := buildteststate.NewManager(buildTestDir, runner)

	// Register an execution for a build task.
	wsIDs := []string{buildteststate.WsStdoutExport, buildteststate.WsStderrExport}
	e := mgr.RegisterExecutionForTest("task-1", buildteststate.BuildTaskKind, wsIDs, false, false, 0, 0)
	c.Assert(e, NotNil)

	// Verify it can be retrieved.
	got := mgr.GetExecutionForTest("task-1")
	c.Assert(got, NotNil)
	c.Check(got, Equals, e)

	// Verify the websocket IDs are populated.
	ch := e.IOConnectedForTest()
	c.Check(ch, NotNil)
}

func (s *managerSuite) TestUnregisterExecution(c *C) {
	st := state.New(nil)
	runner := state.NewTaskRunner(st)
	buildTestDir := c.MkDir()
	mgr := buildteststate.NewManager(buildTestDir, runner)

	wsIDs := []string{buildteststate.WsStdoutExport, buildteststate.WsStderrExport}
	mgr.RegisterExecutionForTest("task-1", buildteststate.BuildTaskKind, wsIDs, false, false, 0, 0)

	// Verify it exists.
	got := mgr.GetExecutionForTest("task-1")
	c.Assert(got, NotNil)

	// Unregister it.
	mgr.UnregisterExecutionForTest("task-1")

	// Verify it's gone.
	got = mgr.GetExecutionForTest("task-1")
	c.Check(got, IsNil)
}

func (s *managerSuite) TestWaitIOConnectedTimeout(c *C) {
	st := state.New(nil)
	runner := state.NewTaskRunner(st)
	buildTestDir := c.MkDir()
	mgr := buildteststate.NewManager(buildTestDir, runner)

	wsIDs := []string{buildteststate.WsStdoutExport, buildteststate.WsStderrExport}
	e := mgr.RegisterExecutionForTest("task-1", buildteststate.BuildTaskKind, wsIDs, false, false, 0, 0)

	// WaitIOConnected should time out since no websockets are connected.
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	err := e.WaitIOConnectedForTest(ctx, "task-1")
	c.Check(err, NotNil)
}

func (s *managerSuite) TestWaitIOConnectedSuccess(c *C) {
	st := state.New(nil)
	runner := state.NewTaskRunner(st)
	buildTestDir := c.MkDir()
	mgr := buildteststate.NewManager(buildTestDir, runner)

	wsIDs := []string{buildteststate.WsStdoutExport, buildteststate.WsStderrExport}
	e := mgr.RegisterExecutionForTest("task-1", buildteststate.BuildTaskKind, wsIDs, false, false, 0, 0)

	// Close the ioConnected channel to simulate all websockets connected.
	ch := e.IOConnectedForTest()
	close(ch)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := e.WaitIOConnectedForTest(ctx, "task-1")
	c.Check(err, IsNil)
}

func (s *managerSuite) TestWebsocketConstants(c *C) {
	c.Check(buildteststate.WsStdoutExport, Equals, "stdout")
	c.Check(buildteststate.WsStderrExport, Equals, "stderr")
}

func (s *managerSuite) TestInteractiveWebsocketConstants(c *C) {
	c.Check(buildteststate.WsStdioExport, Equals, "stdio")
	c.Check(buildteststate.WsControlExport, Equals, "control")
}

func (s *managerSuite) TestRegisterExecutionInteractive(c *C) {
	st := state.New(nil)
	runner := state.NewTaskRunner(st)
	buildTestDir := c.MkDir()
	mgr := buildteststate.NewManager(buildTestDir, runner)

	// Register an execution with interactive mode.
	wsIDs := []string{buildteststate.WsStdioExport, buildteststate.WsControlExport}
	e := mgr.RegisterExecutionForTest("task-1", buildteststate.BuildTaskKind, wsIDs, true, true, 0, 0)
	c.Assert(e, NotNil)

	// Verify it can be retrieved.
	got := mgr.GetExecutionForTest("task-1")
	c.Assert(got, NotNil)
	c.Check(got, Equals, e)

	// Verify the websocket IDs are populated.
	ch := e.IOConnectedForTest()
	c.Check(ch, NotNil)
}

func (s *managerSuite) TestRegisterExecutionNonInteractive(c *C) {
	st := state.New(nil)
	runner := state.NewTaskRunner(st)
	buildTestDir := c.MkDir()
	mgr := buildteststate.NewManager(buildTestDir, runner)

	// Register an execution without interactive mode (default).
	wsIDs := []string{buildteststate.WsStdoutExport, buildteststate.WsStderrExport}
	e := mgr.RegisterExecutionForTest("task-1", buildteststate.BuildTaskKind, wsIDs, false, false, 0, 0)
	c.Assert(e, NotNil)

	// Verify it can be retrieved.
	got := mgr.GetExecutionForTest("task-1")
	c.Assert(got, NotNil)
	c.Check(got, Equals, e)
}

func (s *managerSuite) TestConnectTimeout(c *C) {
	c.Check(buildteststate.ConnectTimeoutExport, Equals, 5*time.Second)
}

func (s *managerSuite) TestEnsure(c *C) {
	st := state.New(nil)
	runner := state.NewTaskRunner(st)
	buildTestDir := c.MkDir()
	mgr := buildteststate.NewManager(buildTestDir, runner)

	err := mgr.Ensure()
	c.Assert(err, IsNil)
}

func (s *managerSuite) TestCleanupBuildTask(c *C) {
	st := state.New(nil)
	runner := state.NewTaskRunner(st)
	buildTestDir := c.MkDir()
	mgr := buildteststate.NewManager(buildTestDir, runner)

	st.Lock()
	args := &buildteststate.BuildArgs{
		SourceTarball: "/some/path.tar.gz",
	}
	ts, err := buildteststate.Build(st, args)
	c.Assert(err, IsNil)
	buildTask := ts.Tasks()[0]
	chg := st.NewChange("build", "Build source with snapcraft")
	chg.AddAll(ts)
	st.Unlock()

	// Verify setup is cached before cleanup.
	st.Lock()
	setupObj := st.Cached(buildteststate.NewBuildSetupKey(buildTask.ID()))
	c.Assert(setupObj, NotNil)
	st.Unlock()

	// Run the build cleanup handler.
	err = mgr.RunCleanupForTest(buildTask)
	c.Assert(err, IsNil)

	// Verify setup cache is cleared after cleanup.
	st.Lock()
	setupObj = st.Cached(buildteststate.NewBuildSetupKey(buildTask.ID()))
	c.Assert(setupObj, IsNil)
	st.Unlock()
}

func (s *managerSuite) TestCleanupTestTask(c *C) {
	st := state.New(nil)
	runner := state.NewTaskRunner(st)
	buildTestDir := c.MkDir()
	mgr := buildteststate.NewManager(buildTestDir, runner)

	st.Lock()
	args := &buildteststate.TestArgs{
		SourceTarball: "/some/path.tar.gz",
	}
	ts, err := buildteststate.Test(st, args)
	c.Assert(err, IsNil)
	testTask := ts.Tasks()[0]
	chg := st.NewChange("test", "Run spread tests")
	chg.AddAll(ts)
	changeID := chg.ID()
	st.Unlock()

	// Create the temp directory that cleanup should remove.
	tempDir := filepath.Join(buildTestDir, "build-test", changeID)
	err = os.MkdirAll(tempDir, 0o755)
	c.Assert(err, IsNil)

	// Verify temp dir exists.
	_, err = os.Stat(tempDir)
	c.Assert(err, IsNil)

	// Run the test cleanup handler.
	err = mgr.RunCleanupForTest(testTask)
	c.Assert(err, IsNil)

	// Verify temp dir is removed after cleanup.
	_, err = os.Stat(tempDir)
	c.Assert(os.IsNotExist(err), Equals, true)
}
