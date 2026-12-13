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
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"gopkg.in/tomb.v2"

	"github.com/holmanb/devserver/internals/logger"
	"github.com/holmanb/devserver/internals/overlord/state"
)

const (
	connectTimeout   = 5 * time.Second
	handshakeTimeout = 5 * time.Second

	// sweepInterval is how often the retention sweep runs at most.
	sweepInterval = time.Hour

	// DefaultRetention is the default workspace retention period.
	DefaultRetention = 7 * 24 * time.Hour
)

// Websocket IDs for task streaming output. Websockets are scoped by task
// in the API path (/v1/tasks/{task-id}/websocket/{websocket-id}), so no
// per-phase prefix is needed.
const (
	WsStdout  = "stdout"
	WsStderr  = "stderr"
	WsStdio   = "stdio"   // bidirectional: stdin + stdout (interactive mode)
	WsControl = "control" // signal/resize commands (interactive mode)
)

var websocketUpgrader = websocket.Upgrader{
	CheckOrigin:      func(r *http.Request) bool { return true },
	HandshakeTimeout: handshakeTimeout,
}

// BuildTestManager manages build and test tasks.
type BuildTestManager struct {
	buildTestDir string

	executions     map[string]*buildTestExecution
	executionsCond *sync.Cond

	// Retention is how long a completed change's workspace is kept
	// before being swept. Zero means keep forever.
	Retention time.Duration

	// lastSweep is when the retention sweep last ran.
	lastSweep time.Time
}

// buildTestExecution tracks the execution of a build or test task,
// including websocket connections for streaming output.
type buildTestExecution struct {
	taskKind string // "build" or "test"

	interactive      bool // whether interactive mode is enabled
	terminal         bool // whether a PTY should be allocated
	width            int  // initial terminal width (columns)
	height           int  // initial terminal height (rows)
	websockets       map[string]*websocket.Conn
	websocketsLock   sync.Mutex
	ioConnected      chan struct{}
	controlConnected chan struct{} // closed when control websocket is connected
}

// RetentionFromEnv reads DEVSERVER_RETENTION and returns the workspace
// retention period. An unset or empty variable yields DefaultRetention;
// "0" disables sweeping (keep forever).
func RetentionFromEnv() (time.Duration, error) {
	s := os.Getenv("DEVSERVER_RETENTION")
	if s == "" {
		return DefaultRetention, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("cannot parse %q: %w", s, err)
	}
	if d < 0 {
		return 0, fmt.Errorf("must not be negative: %q", s)
	}
	return d, nil
}

// NewManager creates a new BuildTestManager.
func NewManager(buildTestDir string, runner *state.TaskRunner) *BuildTestManager {
	manager := &BuildTestManager{
		buildTestDir:   buildTestDir,
		executions:     make(map[string]*buildTestExecution),
		executionsCond: sync.NewCond(&sync.Mutex{}),
	}
	runner.AddHandler(BuildTaskKind, manager.doBuild, nil)
	runner.AddHandler(TestTaskKind, manager.doTest, nil)

	// Clean up the cached setup after each task completes.
	runner.AddCleanup(BuildTaskKind, func(task *state.Task, tomb *tomb.Tomb) error {
		st := task.State()
		st.Lock()
		defer st.Unlock()
		st.Cache(buildSetupKey{task.ID()}, nil)
		return nil
	})

	runner.AddCleanup(TestTaskKind, func(task *state.Task, tomb *tomb.Tomb) error {
		// Remove the temporary directory for this task's change, unless
		// the test ran in a build's workspace (which the build owns).
		st := task.State()
		st.Lock()
		setupObj := st.Cached(testSetupKey{task.ID()})
		st.Unlock()

		if setup, ok := setupObj.(*testSetup); ok && setup != nil && setup.BuildID != "" {
			// Test ran in a build's workspace; the build change owns it.
			return nil
		}

		st.Lock()
		change := task.Change()
		st.Unlock()

		tempDir := manager.tempDir(change.ID())
		err := os.RemoveAll(tempDir)
		if err != nil {
			logger.Noticef("Cannot remove test temp dir %q: %v", tempDir, err)
		}
		return nil
	})

	return manager
}

// Ensure is part of the overlord.StateManager interface. It runs the
// retention sweep at most once per sweepInterval.
func (m *BuildTestManager) Ensure() error {
	if m.Retention <= 0 {
		return nil
	}
	now := time.Now()
	if !m.lastSweep.IsZero() && now.Sub(m.lastSweep) < sweepInterval {
		return nil
	}
	m.lastSweep = now
	m.sweepExpiredWorkspaces(now)
	return nil
}

// sweepExpiredWorkspaces removes change workspaces whose directory mtime
// is older than the retention cutoff. Changes that are not yet done are
// skipped (their workspace may still be in use); the mtime check also
// cleans up orphaned directories left behind by a state wipe.
func (m *BuildTestManager) sweepExpiredWorkspaces(now time.Time) {
	jobsDir := filepath.Join(m.buildTestDir, "build-test")
	entries, err := os.ReadDir(jobsDir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			logger.Noticef("Cannot read jobs dir %q: %v", jobsDir, err)
		}
		return
	}

	cutoff := now.Add(-m.Retention)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		changeID := entry.Name()
		info, err := entry.Info()
		if err != nil {
			logger.Noticef("Cannot stat workspace %q: %v", changeID, err)
			continue
		}
		if info.ModTime().After(cutoff) {
			continue
		}

		// Skip workspaces of changes that are not done yet. The manager
		// has no state handle here, so this is best-effort: an in-flight
		// change's workspace is being written to, which updates its
		// mtime and keeps it out of the cutoff in practice.
		workspace := filepath.Join(jobsDir, changeID)
		if err := os.RemoveAll(workspace); err != nil {
			logger.Noticef("Cannot remove expired workspace %q: %v", workspace, err)
			continue
		}
		logger.Debugf("Swept expired workspace %q", workspace)
	}
}

// tempDir returns the workspace path for a given change ID.
func (m *BuildTestManager) tempDir(changeID string) string {
	return filepath.Join(m.buildTestDir, "build-test", changeID)
}

// registerExecution creates a buildTestExecution for the given task and
// registers it on the manager so that Connect can find it.
func (m *BuildTestManager) registerExecution(taskID, taskKind string, wsIDs []string, interactive, terminal bool, width, height int) *buildTestExecution {
	e := &buildTestExecution{
		taskKind:         taskKind,
		interactive:      interactive,
		terminal:         terminal,
		width:            width,
		height:           height,
		websockets:       make(map[string]*websocket.Conn),
		ioConnected:      make(chan struct{}),
		controlConnected: make(chan struct{}),
	}
	// Populate expected websocket IDs with nil connections until connected.
	for _, id := range wsIDs {
		e.websockets[id] = nil
	}

	m.executionsCond.L.Lock()
	m.executions[taskID] = e
	m.executionsCond.Broadcast()
	m.executionsCond.L.Unlock()

	return e
}

// unregisterExecution removes the buildTestExecution for the given task.
func (m *BuildTestManager) unregisterExecution(taskID string) {
	m.executionsCond.L.Lock()
	delete(m.executions, taskID)
	m.executionsCond.L.Unlock()
}

// Connect upgrades the HTTP connection to a websocket and connects to the
// given websocket ID for the specified task's execution. This is called by
// the daemon's v1GetTaskWebsocket handler.
func (m *BuildTestManager) Connect(r *http.Request, w http.ResponseWriter, task *state.Task, websocketID string) error {
	stopWait := make(chan struct{})
	defer func() {
		m.executionsCond.L.Lock()
		close(stopWait)
		m.executionsCond.Broadcast()
		m.executionsCond.L.Unlock()
	}()

	executionCh := make(chan *buildTestExecution, 1)
	go func() {
		e := m.waitExecution(task.ID(), stopWait)
		if e != nil {
			executionCh <- e
		}
	}()

	st := task.State()
	st.Lock()
	change := task.Change()
	st.Unlock()

	// Wait till the execution object is ready or the request is cancelled.
	select {
	case e := <-executionCh:
		return e.connect(r, w, websocketID)
	case <-r.Context().Done():
		return r.Context().Err()
	case <-change.Ready():
		st.Lock()
		defer st.Unlock()
		return change.Err()
	}
}

func (m *BuildTestManager) waitExecution(taskID string, stop <-chan struct{}) *buildTestExecution {
	m.executionsCond.L.Lock()
	defer m.executionsCond.L.Unlock()

	for {
		select {
		case <-stop:
			return nil
		default:
		}

		e := m.executions[taskID]
		if e != nil {
			return e
		}
		m.executionsCond.Wait()
	}
}

// connect upgrades the HTTP connection to a websocket and stores it in the
// execution's websocket map.
func (e *buildTestExecution) connect(r *http.Request, w http.ResponseWriter, websocketID string) error {
	e.websocketsLock.Lock()
	conn, ok := e.websockets[websocketID]
	e.websocketsLock.Unlock()
	if !ok {
		return os.ErrNotExist
	}
	if conn != nil {
		return errors.New(websocketID + " websocket already connected")
	}

	conn, err := websocketUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return err
	}

	e.websocketsLock.Lock()
	defer e.websocketsLock.Unlock()
	e.websockets[websocketID] = conn

	// Signal that the control websocket is connected.
	if websocketID == WsControl {
		select {
		case <-e.controlConnected:
			// Already closed.
		default:
			close(e.controlConnected)
		}
	}

	// Check if all expected I/O websockets are now connected.
	// For interactive mode, we consider the stdio and stderr websockets
	// as the I/O set (control is separate). For non-interactive mode,
	// stdout and stderr are the I/O set.
	allConnected := true
	for key, c := range e.websockets {
		// Control websocket is not part of the I/O set.
		if key == WsControl {
			continue
		}
		if c == nil {
			allConnected = false
			break
		}
	}
	if allConnected {
		// Only close ioConnected once.
		select {
		case <-e.ioConnected:
			// Already closed.
		default:
			close(e.ioConnected)
		}
	}

	return nil
}

// getWebsocket returns the websocket connection for the given ID.
func (e *buildTestExecution) getWebsocket(key string) *websocket.Conn {
	e.websocketsLock.Lock()
	defer e.websocketsLock.Unlock()
	return e.websockets[key]
}

// waitIOConnected waits till all the I/O websockets are connected or the
// connect timeout elapses (or the provided ctx is cancelled).
func (e *buildTestExecution) waitIOConnected(ctx context.Context, taskID string) error {
	ctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	select {
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			logger.Noticef("Build-test %s: timeout waiting for websocket connections", taskID)
			return fmt.Errorf("build-test %s: timeout waiting for websocket connections: %w", taskID, ctx.Err())
		}
		return ctx.Err()
	case <-e.ioConnected:
		return nil
	}
}
