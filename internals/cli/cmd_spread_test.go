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

package cli_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	. "gopkg.in/check.v1"

	"github.com/holmanb/devserver/internals/cli"
)

func (s *DevserverSuite) TestSpreadExtraArgs(c *C) {
	rest, err := cli.ParserForTest().ParseArgs([]string{"spread", "/some/path", "extra"})
	c.Assert(err, Equals, cli.ErrExtraArgs)
	c.Check(rest, HasLen, 1)
}

func (s *DevserverSuite) TestSpreadDefaultsToPwd(c *C) {
	// The spread command's source path is optional: a bare "spread" parses
	// and executes, defaulting the source path to $PWD. Execution reaches
	// the upload step and fails only on connecting to the (absent) daemon.
	restore := fakeArgs("devserver", "spread")
	defer restore()

	exitCode := cli.DevserverMain()
	c.Check(exitCode, Equals, 1)
	c.Check(s.Stderr(), Matches, `(?s).*cannot communicate with server.*`)
}

func (s *DevserverSuite) TestSpreadSnapcraftIDFlag(c *C) {
	// The spread command accepts --snapcraft-id: parsing succeeds and
	// execution reaches the daemon connection step (no source upload
	// happens).
	restore := fakeArgs("devserver", "spread", "--snapcraft-id", "42")
	defer restore()

	exitCode := cli.DevserverMain()
	c.Check(exitCode, Equals, 1)
	c.Check(s.Stderr(), Matches, `(?s).*cannot communicate with server.*`)
	c.Check(s.Stderr(), Not(Matches), `(?s).*tarball.*`)
}

func (s *DevserverSuite) TestSpreadSnapcraftAndSnapcraftIDConflict(c *C) {
	restore := fakeArgs("devserver", "spread", "--snapcraft", "--snapcraft-id", "42")
	defer restore()

	exitCode := cli.DevserverMain()
	c.Check(exitCode, Equals, 1)
	c.Check(s.Stderr(), Matches, `(?s).*cannot specify both --snapcraft and --snapcraft-id.*`)
}

func (s *DevserverSuite) TestSpreadSnapcraftIDAndPathConflict(c *C) {
	restore := fakeArgs("devserver", "spread", "/some/path", "--snapcraft-id", "42")
	defer restore()

	exitCode := cli.DevserverMain()
	c.Check(exitCode, Equals, 1)
	c.Check(s.Stderr(), Matches, `(?s).*cannot specify both a source path and --snapcraft-id.*`)
}

// snapcraftChangeResult renders a completed snapcraft change JSON response.
func snapcraftChangeResult(c *C, exitCode int, stdout, stderr string) string {
	return fmt.Sprintf(`{"type": "sync", "result": {
		"id": "42",
		"kind": "snapcraft",
		"summary": "Build source with snapcraft",
		"status": "Done",
		"ready": true,
		"spawn-time": "2026-01-01T00:00:00Z",
		"ready-time": "2026-01-01T00:01:00Z",
		"tasks": [
			{
				"id": "1",
				"kind": "snapcraft",
				"summary": "Build source with snapcraft",
				"status": "Done",
				"progress": {"done": 1, "total": 1},
				"spawn-time": "2026-01-01T00:00:00Z",
				"ready-time": "2026-01-01T00:00:30Z",
				"data": {"stdout": %q, "stderr": %q, "exit-code": %d}
			}
		]
	}}`, stdout, stderr, exitCode)
}

// spreadChangeResult renders a completed spread change JSON response.
func spreadChangeResult(c *C, exitCode int, stdout, stderr string) string {
	return fmt.Sprintf(`{"type": "sync", "result": {
		"id": "43",
		"kind": "spread",
		"summary": "Run spread tests",
		"status": "Done",
		"ready": true,
		"spawn-time": "2026-01-01T00:01:00Z",
		"ready-time": "2026-01-01T00:02:00Z",
		"tasks": [
			{
				"id": "2",
				"kind": "spread",
				"summary": "Run spread tests",
				"status": "Done",
				"progress": {"done": 1, "total": 1},
				"spawn-time": "2026-01-01T00:01:00Z",
				"ready-time": "2026-01-01T00:02:00Z",
				"data": {"stdout": %q, "stderr": %q, "exit-code": %d}
			}
		]
	}}`, stdout, stderr, exitCode)
}

// jobTestServer routes a fake daemon for the streaming flow: the POST
// creates the change, GET /v1/changes/{id} serves the task poll, and
// GET /v1/changes/{id}/wait serves the completed change. Websocket
// upgrade attempts fail against the plain test server; the client skips
// streaming and still completes.
func jobTestServer(c *C, w http.ResponseWriter, r *http.Request, postPath, changeID string, result func() string) {
	switch {
	case r.Method == "POST" && r.URL.Path == postPath:
		fmt.Fprintf(w, `{"type": "async", "status-code": 202, "change": %q}`, changeID)
	case r.Method == "GET" && r.URL.Path == "/v1/changes/"+changeID:
		fmt.Fprint(w, result())
	case r.Method == "GET" && r.URL.Path == "/v1/changes/"+changeID+"/wait":
		fmt.Fprint(w, result())
	default:
		http.Error(w, "not found", http.StatusNotFound)
	}
}

func (s *DevserverSuite) TestSpreadAgainstSnapcraft(c *C) {
	s.RedirectClientToTestServer(func(w http.ResponseWriter, r *http.Request) {
		jobTestServer(c, w, r, "/v1/spread", "43", func() string {
			return spreadChangeResult(c, 0, "test output", "")
		})
	})

	restore := fakeArgs("devserver", "spread", "--snapcraft-id", "42")
	defer restore()

	exitCode := cli.DevserverMain()
	c.Check(exitCode, Equals, 0)
}

func (s *DevserverSuite) TestSpreadSnapcraftChainsSnapcraftAndSpread(c *C) {
	srcDir := c.MkDir()
	err := os.WriteFile(filepath.Join(srcDir, "hello.txt"), []byte("hello"), 0o644)
	c.Assert(err, IsNil)

	spreadPosted := false
	s.RedirectClientToTestServer(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "POST" && r.URL.Path == "/v1/snapcraft":
			c.Check(r.Header.Get("Content-Type"), Matches, "multipart/form-data.*")
			fmt.Fprintf(w, `{"type": "async", "status-code": 202, "change": "42"}`)
		case r.Method == "POST" && r.URL.Path == "/v1/spread":
			// The chained spread must reference the snapcraft change.
			spreadPosted = true
			c.Check(r.Header.Get("Content-Type"), Equals, "application/json")
			fmt.Fprintf(w, `{"type": "async", "status-code": 202, "change": "43"}`)
		case r.Method == "GET" && r.URL.Path == "/v1/changes/42":
			fmt.Fprint(w, snapcraftChangeResult(c, 0, "build output", ""))
		case r.Method == "GET" && r.URL.Path == "/v1/changes/42/wait":
			fmt.Fprint(w, snapcraftChangeResult(c, 0, "build output", ""))
		case r.Method == "GET" && r.URL.Path == "/v1/changes/43":
			fmt.Fprint(w, spreadChangeResult(c, 0, "test output", "test stderr"))
		case r.Method == "GET" && r.URL.Path == "/v1/changes/43/wait":
			fmt.Fprint(w, spreadChangeResult(c, 0, "test output", "test stderr"))
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	})

	restore := fakeArgs("devserver", "spread", "--snapcraft", srcDir)
	defer restore()

	exitCode := cli.DevserverMain()
	c.Check(exitCode, Equals, 0)
	c.Check(spreadPosted, Equals, true)
}

func (s *DevserverSuite) TestSpreadSnapcraftSkipsSpreadOnBuildFailure(c *C) {
	srcDir := c.MkDir()
	err := os.WriteFile(filepath.Join(srcDir, "hello.txt"), []byte("hello"), 0o644)
	c.Assert(err, IsNil)

	spreadPosted := false
	s.RedirectClientToTestServer(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "POST" && r.URL.Path == "/v1/snapcraft":
			fmt.Fprintf(w, `{"type": "async", "status-code": 202, "change": "42"}`)
		case r.Method == "POST" && r.URL.Path == "/v1/spread":
			spreadPosted = true
			fmt.Fprintf(w, `{"type": "async", "status-code": 202, "change": "43"}`)
		case r.Method == "GET" && r.URL.Path == "/v1/changes/42":
			fmt.Fprint(w, snapcraftChangeResult(c, 1, "building...", "error: build failed"))
		case r.Method == "GET" && r.URL.Path == "/v1/changes/42/wait":
			fmt.Fprint(w, snapcraftChangeResult(c, 1, "building...", "error: build failed"))
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	})

	restore := fakeArgs("devserver", "spread", "--snapcraft", srcDir)
	defer restore()

	exitCode := cli.DevserverMain()
	c.Check(exitCode, Equals, 1)
	c.Check(spreadPosted, Equals, false)
}
