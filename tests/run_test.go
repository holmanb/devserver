//go:build integration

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

package tests

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestStartup tests that the daemon starts up and logs readiness.
func TestStartup(t *testing.T) {
	buildTestDir := t.TempDir()

	_, stderrCh := devserverDaemon(t, buildTestDir, "run")
	waitForLog(t, stderrCh, "devserver", fmt.Sprintf(`"event":"sys_startup:%d","description":"Starting daemon"`, os.Getuid()), 3*time.Second)
	waitForLog(t, stderrCh, "devserver", "Started daemon", 3*time.Second)
}

// TestCreateDirs tests that the daemon creates the devserver directory on
// startup with the `--create-dirs` option.
func TestCreateDirs(t *testing.T) {
	tmpDir := t.TempDir()
	buildTestDir := filepath.Join(tmpDir, "devserver")

	_, stderrCh := devserverDaemon(t, buildTestDir, "run", "--create-dirs")
	waitForLog(t, stderrCh, "devserver", "Started daemon", 3*time.Second)

	st, err := os.Stat(buildTestDir)
	if err != nil {
		t.Fatalf("devserver run --create-dirs didn't create devserver directory: %v", err)
	}
	if !st.IsDir() {
		t.Fatalf("devserver dir %s is not a directory: %v", buildTestDir, err)
	}
}

// TestHTTPPort tests that the daemon starts the HTTP API on the given port
// with the `--http` option, and that /v1/health responds.
func TestHTTPPort(t *testing.T) {
	buildTestDir := t.TempDir()

	port := "61382"
	_, stderrCh := devserverDaemon(t, buildTestDir, "run", "--http=:"+port)
	waitForLog(t, stderrCh, "devserver", "Started daemon", 3*time.Second)

	resp, err := http.Get(fmt.Sprintf("http://localhost:%s/v1/health", port))
	if err != nil {
		t.Fatalf("port %s is not being listened by : %v", port, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("error checking devserver /v1/health on port %s: %v", port, err)
	}
}

// TestPersistDefault tests that the daemon persists the state to the disk
// by default without setting the environment variable `DEVSERVER_PERSIST`.
func TestPersistDefault(t *testing.T) {
	buildTestDir := t.TempDir()

	_, stderrCh := devserverDaemon(t, buildTestDir, "run")
	waitForLog(t, stderrCh, "devserver", "Started daemon", 3*time.Second)

	_, err := os.Stat(filepath.Join(buildTestDir, ".devserver.state"))
	if err != nil {
		t.Fatalf("Devserver run without setting DEVSERVER_PERSIST didn't create the state file: %v", err)
	}
}

// TestPersistNever tests that when the environment variable `DEVSERVER_PERSIST`
// is set to "never", the daemon does not persist its state to the disk.
func TestPersistNever(t *testing.T) {
	t.Setenv("DEVSERVER_PERSIST", "never")
	buildTestDir := t.TempDir()

	_, stderrCh := devserverDaemon(t, buildTestDir, "run")
	waitForLog(t, stderrCh, "devserver", "Started daemon", 3*time.Second)

	_, err := os.Stat(filepath.Join(buildTestDir, ".devserver.state"))
	if err == nil {
		t.Fatalf("devserver run with DEVSERVER_PERSIST set to 'never' still created the state file")
	}
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("devserver run with DEVSERVER_PERSIST set to 'never' got error other than ErrNotExist: %v", err)
	}
}

// TestChangesOverHTTP tests that the changes command works against a running
// daemon over the HTTP API.
func TestChangesOverHTTP(t *testing.T) {
	buildTestDir := t.TempDir()

	port := "61383"
	_, stderrCh := devserverDaemon(t, buildTestDir, "run", "--http=:"+port)
	waitForLog(t, stderrCh, "devserver", "Started daemon", 3*time.Second)

	t.Setenv("DEVSERVER_BASEURL", fmt.Sprintf("http://localhost:%s", port))
	output := runDevserverCommand(t, buildTestDir, "changes")
	if output == "" {
		t.Fatal("changes command returned no output")
	}
}
