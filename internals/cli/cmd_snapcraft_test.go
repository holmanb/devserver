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

func (s *DevserverSuite) TestSnapcraftExtraArgs(c *C) {
	rest, err := cli.ParserForTest().ParseArgs([]string{"snapcraft", "/some/path", "extra"})
	c.Assert(err, Equals, cli.ErrExtraArgs)
	c.Check(rest, HasLen, 1)
}

func (s *DevserverSuite) TestSnapcraftDefaultsToPwd(c *C) {
	// The snapcraft command's source path is optional: a bare "snapcraft"
	// parses and executes, defaulting the source path to $PWD. Since $PWD
	// here is a real directory, execution proceeds to the upload step and
	// fails only on connecting to the (absent) daemon — proving the
	// positional arg is optional.
	restore := fakeArgs("devserver", "snapcraft")
	defer restore()

	exitCode := cli.DevserverMain()
	c.Check(exitCode, Equals, 1)
	c.Check(s.Stderr(), Matches, `(?s).*cannot communicate with server.*`)
}

func (s *DevserverSuite) TestSnapcraftSuccess(c *C) {
	srcDir := c.MkDir()
	err := os.WriteFile(filepath.Join(srcDir, "hello.txt"), []byte("hello"), 0o644)
	c.Assert(err, IsNil)

	uploaded := false
	s.RedirectClientToTestServer(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "POST" && r.URL.Path == "/v1/snapcraft":
			uploaded = true
			c.Check(r.Header.Get("Content-Type"), Matches, "multipart/form-data.*")
			fmt.Fprintf(w, `{"type": "async", "status-code": 202, "change": "42"}`)
		case r.Method == "GET" && r.URL.Path == "/v1/changes/42":
			// Task poll from the streaming path.
			fmt.Fprint(w, snapcraftChangeResult(c, 0, "build output", ""))
		case r.Method == "GET" && r.URL.Path == "/v1/changes/42/wait":
			fmt.Fprint(w, snapcraftChangeResult(c, 0, "build output", ""))
		default:
			// Websocket upgrade attempts fail against the plain test
			// server; the client skips streaming and still completes.
			http.Error(w, "not found", http.StatusNotFound)
		}
	})

	restore := fakeArgs("devserver", "snapcraft", srcDir)
	defer restore()

	exitCode := cli.DevserverMain()
	c.Check(exitCode, Equals, 0)
	c.Check(uploaded, Equals, true)
}
