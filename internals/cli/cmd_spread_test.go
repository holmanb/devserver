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

	. "gopkg.in/check.v1"

	"github.com/holmanb/devserver/internals/cli"
)

func (s *DevserverSuite) TestTestExtraArgs(c *C) {
	rest, err := cli.ParserForTest().ParseArgs([]string{"test", "/some/path", "extra"})
	c.Assert(err, Equals, cli.ErrExtraArgs)
	c.Check(rest, HasLen, 1)
}

func (s *DevserverSuite) TestTestDefaultsToPwd(c *C) {
	// The test command's source path is optional: a bare "test" parses
	// and executes, defaulting the source path to $PWD. Execution reaches
	// the upload step and fails only on connecting to the (absent) daemon.
	restore := fakeArgs("devserver", "test")
	defer restore()

	exitCode := cli.DevserverMain()
	c.Check(exitCode, Equals, 1)
	c.Check(s.Stderr(), Matches, `(?s).*cannot communicate with server.*`)
}

func (s *DevserverSuite) TestTestBuildFlag(c *C) {
	// The test command accepts --build: parsing succeeds and execution
	// reaches the daemon connection step (no source upload happens).
	restore := fakeArgs("devserver", "test", "--build", "42")
	defer restore()

	exitCode := cli.DevserverMain()
	c.Check(exitCode, Equals, 1)
	c.Check(s.Stderr(), Matches, `(?s).*cannot communicate with server.*`)
	c.Check(s.Stderr(), Not(Matches), `(?s).*tarball.*`)
}

// buildChangeResult renders a completed build change JSON response.
func buildChangeResult(c *C, exitCode int, stdout, stderr string) string {
	return fmt.Sprintf(`{"type": "sync", "result": {
		"id": "42",
		"kind": "build",
		"summary": "Build source with snapcraft",
		"status": "Done",
		"ready": true,
		"spawn-time": "2026-01-01T00:00:00Z",
		"ready-time": "2026-01-01T00:01:00Z",
		"tasks": [
			{
				"id": "1",
				"kind": "build",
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

// testChangeResult renders a completed test change JSON response.
func testChangeResult(c *C, exitCode int, stdout, stderr string) string {
	return fmt.Sprintf(`{"type": "sync", "result": {
		"id": "43",
		"kind": "test",
		"summary": "Run spread tests",
		"status": "Done",
		"ready": true,
		"spawn-time": "2026-01-01T00:01:00Z",
		"ready-time": "2026-01-01T00:02:00Z",
		"tasks": [
			{
				"id": "2",
				"kind": "test",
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

func (s *DevserverSuite) TestTestAgainstBuild(c *C) {
	requestCount := 0
	s.RedirectClientToTestServer(func(w http.ResponseWriter, r *http.Request) {
		switch requestCount {
		case 0:
			c.Check(r.Method, Equals, "POST")
			c.Check(r.URL.Path, Equals, "/v1/tests")
			c.Check(r.Header.Get("Content-Type"), Equals, "application/json")
			fmt.Fprintf(w, `{"type": "async", "status-code": 202, "change": "43"}`)
		case 1:
			c.Check(r.URL.Path, Equals, "/v1/changes/43/wait")
			fmt.Fprint(w, testChangeResult(c, 0, "test output", ""))
		default:
			c.Fatalf("unexpected request %d", requestCount)
		}
		requestCount++
	})

	restore := fakeArgs("devserver", "test", "--build", "42")
	defer restore()

	exitCode := cli.DevserverMain()
	c.Check(exitCode, Equals, 0)

	output := s.Stdout()
	c.Check(output, Matches, `(?s).*TEST.*Exit code: 0.*test output.*`)
}
