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

func (s *DevserverSuite) TestBuildTestExtraArgs(c *C) {
	rest, err := cli.ParserForTest().ParseArgs([]string{"build-test", "/some/path", "extra"})
	c.Assert(err, Equals, cli.ErrExtraArgs)
	c.Check(rest, HasLen, 1)
}

func (s *DevserverSuite) TestBuildTestMissingPath(c *C) {
	_, err := cli.ParserForTest().ParseArgs([]string{"build-test"})
	c.Assert(err, NotNil)
	c.Check(err, ErrorMatches, `.*required argument.*`)
}

func (s *DevserverSuite) TestBuildTestDebugFlag(c *C) {
	// Test that the --debug flag is recognized by the parser.
	// We verify this by parsing with --debug and a valid source path,
	// but with extra args to avoid actual execution.
	_, err := cli.ParserForTest().ParseArgs([]string{"build-test", "--debug", "/some/path", "extra"})
	// Should fail with ErrExtraArgs, which means --debug was accepted.
	c.Assert(err, Equals, cli.ErrExtraArgs)
}

func (s *DevserverSuite) TestBuildTestSuccess(c *C) {
	srcDir := c.MkDir()
	err := os.WriteFile(filepath.Join(srcDir, "hello.txt"), []byte("hello"), 0o644)
	c.Assert(err, IsNil)

	requestCount := 0
	s.RedirectClientToTestServer(func(w http.ResponseWriter, r *http.Request) {
		switch requestCount {
		case 0:
			// First request: POST /v1/builds
			c.Check(r.Method, Equals, "POST")
			c.Check(r.URL.Path, Equals, "/v1/builds")
			c.Check(r.Header.Get("Content-Type"), Matches, "multipart/form-data.*")
			fmt.Fprintf(w, `{"type": "async", "status-code": 202, "change": "42"}`)
		case 1:
			// Second request: GET /v1/changes/42/wait
			c.Check(r.Method, Equals, "GET")
			c.Check(r.URL.Path, Equals, "/v1/changes/42/wait")
			fmt.Fprint(w, buildChangeResult(c, 0, "build output", ""))
		case 2:
			// Third request: POST /v1/tests referencing the build.
			c.Check(r.Method, Equals, "POST")
			c.Check(r.URL.Path, Equals, "/v1/tests")
			c.Check(r.Header.Get("Content-Type"), Equals, "application/json")
			fmt.Fprintf(w, `{"type": "async", "status-code": 202, "change": "43"}`)
		case 3:
			// Fourth request: GET /v1/changes/43/wait
			c.Check(r.Method, Equals, "GET")
			c.Check(r.URL.Path, Equals, "/v1/changes/43/wait")
			fmt.Fprint(w, testChangeResult(c, 0, "test output", "test stderr"))
		default:
			c.Fatalf("unexpected request %d: %s %s", requestCount, r.Method, r.URL.Path)
		}
		requestCount++
	})

	restore := fakeArgs("devserver", "build-test", srcDir)
	defer restore()

	exitCode := cli.DevserverMain()
	c.Check(exitCode, Equals, 0)

	output := s.Stdout()
	c.Check(output, Matches, `(?s)BUILD.*Exit code: 0.*build output.*TEST.*Exit code: 0.*test output.*test stderr.*`)
}

func (s *DevserverSuite) TestBuildTestBuildFailure(c *C) {
	srcDir := c.MkDir()
	err := os.WriteFile(filepath.Join(srcDir, "hello.txt"), []byte("hello"), 0o644)
	c.Assert(err, IsNil)

	requestCount := 0
	s.RedirectClientToTestServer(func(w http.ResponseWriter, r *http.Request) {
		switch requestCount {
		case 0:
			fmt.Fprintf(w, `{"type": "async", "status-code": 202, "change": "42"}`)
		case 1:
			fmt.Fprint(w, buildChangeResult(c, 1, "building...", "error: build failed"))
		default:
			c.Fatalf("unexpected request %d", requestCount)
		}
		requestCount++
	})

	restore := fakeArgs("devserver", "build-test", srcDir)
	defer restore()

	exitCode := cli.DevserverMain()
	c.Check(exitCode, Equals, 1)

	output := s.Stdout()
	c.Check(output, Matches, `(?s)BUILD.*Exit code: 1.*build failed.*`)
	c.Check(output, Not(Matches), `(?s)TEST.*`)
}

func (s *DevserverSuite) TestBuildTestNonexistentPath(c *C) {
	restore := fakeArgs("devserver", "build-test", "/nonexistent/path")
	defer restore()

	exitCode := cli.DevserverMain()
	c.Check(exitCode, Equals, 1)
	c.Check(s.Stderr(), Matches, `(?s).*cannot create source tarball.*`)
}
