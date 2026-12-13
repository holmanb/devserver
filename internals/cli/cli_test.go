package cli_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"golang.org/x/term"
	. "gopkg.in/check.v1"

	"github.com/holmanb/devserver/client"
	"github.com/holmanb/devserver/cmd"
	"github.com/holmanb/devserver/internals/cli"
	"github.com/holmanb/devserver/internals/testutil"
)

// Hook up check.v1 into the "go test" runner
func Test(t *testing.T) {
	testutil.PrintGoroutineLeaks(t, TestingT)
}

type BaseDevserverSuite struct {
	testutil.BaseTest
	stdin        *bytes.Buffer
	stdout       *bytes.Buffer
	stderr       *bytes.Buffer
	password     string
	buildTestDir string

	AuthFile string
}

func (s *BaseDevserverSuite) readPassword(fd int) ([]byte, error) {
	return []byte(s.password), nil
}

func (s *BaseDevserverSuite) SetUpTest(c *C) {
	s.BaseTest.SetUpTest(c)

	s.buildTestDir = c.MkDir()
	os.Setenv("DEVSERVER", s.buildTestDir)

	s.stdin = bytes.NewBuffer(nil)
	s.stdout = bytes.NewBuffer(nil)
	s.stderr = bytes.NewBuffer(nil)
	s.password = ""

	cli.Stdin = s.stdin
	cli.Stdout = s.stdout
	cli.Stderr = s.stderr
	cli.ReadPassword = s.readPassword

	s.AddCleanup(cli.FakeIsStdoutTTY(false))
	s.AddCleanup(cli.FakeIsStdinTTY(false))

	oldConfigHome := os.Getenv("XDG_CONFIG_HOME")
	s.AddCleanup(func() {
		os.Setenv("XDG_CONFIG_HOME", oldConfigHome)
	})
	configHome := c.MkDir()
	os.Setenv("XDG_CONFIG_HOME", configHome)
}

func (s *BaseDevserverSuite) TearDownTest(c *C) {
	os.Setenv("DEVSERVER", "")
	os.Setenv("DEVSERVER_SOCKET", "")

	cli.Stdin = os.Stdin
	cli.Stdout = os.Stdout
	cli.Stderr = os.Stderr
	cli.ReadPassword = term.ReadPassword

	s.BaseTest.TearDownTest(c)
}

func (s *BaseDevserverSuite) Stdout() string {
	return s.stdout.String()
}

func (s *BaseDevserverSuite) Stderr() string {
	return s.stderr.String()
}

func (s *BaseDevserverSuite) ResetStdStreams() {
	s.stdin.Reset()
	s.stdout.Reset()
	s.stderr.Reset()
}

func (s *BaseDevserverSuite) RedirectClientToTestServer(handler func(http.ResponseWriter, *http.Request)) {
	server := httptest.NewServer(http.HandlerFunc(handler))
	s.BaseTest.AddCleanup(func() { server.Close() })
	s.BaseTest.AddCleanup(cli.FakeClientConfigBaseURL(server.URL))
}

// DecodedRequestBody returns the JSON-decoded body of the request.
func DecodedRequestBody(c *C, r *http.Request) map[string]any {
	var body map[string]any
	decoder := json.NewDecoder(r.Body)
	decoder.UseNumber()
	err := decoder.Decode(&body)
	c.Assert(err, IsNil)
	return body
}

// EncodeResponseBody writes JSON-serialized body to the response writer.
func EncodeResponseBody(c *C, w http.ResponseWriter, body any) {
	encoder := json.NewEncoder(w)
	err := encoder.Encode(body)
	c.Assert(err, IsNil)
}

func fakeArgs(args ...string) (restore func()) {
	old := os.Args
	os.Args = args
	return func() { os.Args = old }
}

func fakeVersion(v string) (restore func()) {
	old := cmd.Version
	cmd.Version = v
	return func() { cmd.Version = old }
}

type DevserverSuite struct {
	BaseDevserverSuite
}

var _ = Suite(&DevserverSuite{})

func (s *DevserverSuite) TestErrorResult(c *C) {
	s.RedirectClientToTestServer(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, `{"type": "error", "result": {"message": "cannot do something"}}`)
	})

	restore := fakeArgs("devserver", "changes")
	defer restore()

	err := cli.RunMain()
	c.Assert(err, ErrorMatches, `cannot do something`)
}

func (s *DevserverSuite) TestRunOptionApplyDefaults(c *C) {
	os.Setenv("DEVSERVER", "")
	os.Setenv("DEVSERVER_SOCKET", "")
	os.Setenv("DEVSERVER_BASEURL", "")
	r := cli.WithDefaultRunOptions(nil)
	c.Assert(r.BuildTestDir, Equals, "/var/lib/devserver/default")
	c.Assert(r.ClientConfig.Socket, Equals, "/var/lib/devserver/default/.devserver.socket")
	c.Assert(r.ClientConfig.BaseURL, Equals, "")

	os.Setenv("DEVSERVER", "/foo")
	r = cli.WithDefaultRunOptions(nil)
	c.Assert(r.BuildTestDir, Equals, "/foo")
	c.Assert(r.ClientConfig.Socket, Equals, "/foo/.devserver.socket")
	c.Assert(r.ClientConfig.BaseURL, Equals, "")

	os.Setenv("DEVSERVER", "/bar")
	os.Setenv("DEVSERVER_SOCKET", "/path/to/socket")
	r = cli.WithDefaultRunOptions(nil)
	c.Assert(r.BuildTestDir, Equals, "/bar")
	c.Assert(r.ClientConfig.Socket, Equals, "/path/to/socket")
	c.Assert(r.ClientConfig.BaseURL, Equals, "")

	os.Setenv("DEVSERVER_BASEURL", "http://localhost:4000")
	r = cli.WithDefaultRunOptions(nil)
	c.Assert(r.ClientConfig.BaseURL, Equals, "http://localhost:4000")

	os.Setenv("DEVSERVER_BASEURL", "https://192.0.2.1:8443")
	r = cli.WithDefaultRunOptions(nil)
	c.Assert(r.ClientConfig.BaseURL, Equals, "https://192.0.2.1:8443")

	// Explicit ClientConfig.BaseURL should override env var.
	os.Setenv("DEVSERVER_BASEURL", "http://localhost:4000")
	r = cli.WithDefaultRunOptions(&cli.RunOptions{
		ClientConfig: &client.Config{BaseURL: "https://other:8443"},
	})
	c.Assert(r.ClientConfig.BaseURL, Equals, "https://other:8443")
}
