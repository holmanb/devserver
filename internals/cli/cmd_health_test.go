// Copyright (c) 2023 Canonical Ltd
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
	"net/url"

	"gopkg.in/check.v1"

	"github.com/holmanb/devserver/internals/cli"
)

func (s *DevserverSuite) TestHealth(c *check.C) {
	s.RedirectClientToTestServer(func(w http.ResponseWriter, r *http.Request) {
		c.Assert(r.Method, check.Equals, "GET")
		c.Assert(r.URL.Path, check.Equals, "/v1/health")
		c.Assert(r.URL.Query(), check.DeepEquals, url.Values{})
		fmt.Fprintf(w, `{
			"type": "sync",
			"status-code": 200,
			"result": {"healthy": true}
		}`)
	})

	restore := fakeArgs("devserver", "health")
	defer restore()

	exitCode := cli.DevserverMain()
	c.Check(exitCode, check.Equals, 0)
	c.Check(s.Stdout(), check.Equals, "healthy\n")
	c.Check(s.Stderr(), check.Equals, "")
}

func (s *DevserverSuite) TestHealthLevel(c *check.C) {
	s.RedirectClientToTestServer(func(w http.ResponseWriter, r *http.Request) {
		c.Assert(r.Method, check.Equals, "GET")
		c.Assert(r.URL.Path, check.Equals, "/v1/health")
		c.Assert(r.URL.Query(), check.DeepEquals, url.Values{"level": {"alive"}})
		fmt.Fprintf(w, `{
			"type": "sync",
			"status-code": 502,
			"result": {"healthy": false}
		}`)
	})

	restore := fakeArgs("devserver", "health", "--level", "alive")
	defer restore()

	exitCode := cli.DevserverMain()
	c.Check(exitCode, check.Equals, 1)
	c.Check(s.Stdout(), check.Equals, "unhealthy\n")
	c.Check(s.Stderr(), check.Equals, "")
}

func (s *DevserverSuite) TestHealthSpecificChecks(c *check.C) {
	s.RedirectClientToTestServer(func(w http.ResponseWriter, r *http.Request) {
		c.Assert(r.Method, check.Equals, "GET")
		c.Assert(r.URL.Path, check.Equals, "/v1/health")
		c.Assert(r.URL.Query(), check.DeepEquals, url.Values{
			"level": {"ready"},
			"names": {"chk1", "chk3"},
		})
		fmt.Fprintf(w, `{
			"type": "sync",
			"status-code": 200,
			"result": {"healthy": true}
		}`)
	})

	restore := fakeArgs("devserver", "health", "--level", "ready", "chk1", "chk3")
	defer restore()

	exitCode := cli.DevserverMain()
	c.Check(exitCode, check.Equals, 0)
	c.Check(s.Stdout(), check.Equals, "healthy\n")
	c.Check(s.Stderr(), check.Equals, "")
}

func (s *DevserverSuite) TestHealthBadLevel(c *check.C) {
	restore := fakeArgs("devserver", "health", "--level", "foo")
	defer restore()

	exitCode := cli.DevserverMain()
	c.Check(exitCode, check.Equals, 1)
	c.Check(s.Stdout(), check.Equals, "")
	c.Check(s.Stderr(), check.Matches, "error: Invalid value .* Allowed values are: alive or ready\n")
}

func (s *DevserverSuite) TestHealthJSON(c *check.C) {
	s.RedirectClientToTestServer(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{
			"type": "sync",
			"status-code": 200,
			"result": {"healthy": true}
		}`)
	})

	restore := fakeArgs("devserver", "health", "--format", "json")
	defer restore()

	exitCode := cli.DevserverMain()
	c.Check(exitCode, check.Equals, 0)
	c.Check(s.Stdout(), check.Equals, `{"healthy":true}`+"\n")
	c.Check(s.Stderr(), check.Equals, "")
}

func (s *DevserverSuite) TestHealthUnhealthyJSON(c *check.C) {
	s.RedirectClientToTestServer(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{
			"type": "sync",
			"status-code": 502,
			"result": {"healthy": false}
		}`)
	})

	restore := fakeArgs("devserver", "health", "--format", "json")
	defer restore()

	exitCode := cli.DevserverMain()
	// Ensure an unhealthy check does not fail with JSON output.
	c.Check(exitCode, check.Equals, 0)
	c.Check(s.Stdout(), check.Equals, `{"healthy":false}`+"\n")
	c.Check(s.Stderr(), check.Equals, "")
}

func (s *DevserverSuite) TestHealthYAML(c *check.C) {
	s.RedirectClientToTestServer(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{
			"type": "sync",
			"status-code": 200,
			"result": {"healthy": true}
		}`)
	})

	restore := fakeArgs("devserver", "health", "--format", "yaml")
	defer restore()

	exitCode := cli.DevserverMain()
	c.Check(exitCode, check.Equals, 0)
	c.Check(s.Stdout(), check.Equals, "healthy: true\n")
	c.Check(s.Stderr(), check.Equals, "")
}

func (s *DevserverSuite) TestHealthUnhealthyYAML(c *check.C) {
	s.RedirectClientToTestServer(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{
			"type": "sync",
			"status-code": 502,
			"result": {"healthy": false}
		}`)
	})

	restore := fakeArgs("devserver", "health", "--format", "yaml")
	defer restore()

	exitCode := cli.DevserverMain()
	// Ensure an unhealthy check does not fail with YAML output.
	c.Check(exitCode, check.Equals, 0)
	c.Check(s.Stdout(), check.Equals, "healthy: false\n")
	c.Check(s.Stderr(), check.Equals, "")
}

func (s *DevserverSuite) TestHealthInvalidFormat(c *check.C) {
	restore := fakeArgs("devserver", "health", "--format", "foobar")
	defer restore()

	exitCode := cli.DevserverMain()
	c.Check(exitCode, check.Equals, 1)
	c.Check(s.Stdout(), check.Equals, "")
	c.Check(s.Stderr(), check.Matches, "error: Invalid value .* Allowed values are: text, json or yaml\n")
}

func (s *DevserverSuite) TestHealthInvalidResponseYAML(c *check.C) {
	s.RedirectClientToTestServer(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		fmt.Fprintf(w, `bad`)
	})

	restore := fakeArgs("devserver", "health", "--format", "yaml")
	defer restore()

	exitCode := cli.DevserverMain()
	c.Check(exitCode, check.Equals, 1)
}

func (s *DevserverSuite) TestHealthInvalidResponseJSON(c *check.C) {
	s.RedirectClientToTestServer(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		fmt.Fprintf(w, `bad`)
	})

	restore := fakeArgs("devserver", "health", "--format", "json")
	defer restore()

	exitCode := cli.DevserverMain()
	c.Check(exitCode, check.Equals, 1)
}
