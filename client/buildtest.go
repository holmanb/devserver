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

package client

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/holmanb/devserver/internals/wsutil"
)

// BuildOptions holds the options for a build request.
type BuildOptions struct {
	// SourcePath is the local path to the source directory to be built.
	// The directory will be tar'd and uploaded to the server.
	SourcePath string

	// Timeout is the optional overall timeout for the operation.
	Timeout time.Duration

	// Stdout is an optional writer for streaming build stdout output.
	// If set, output is streamed in real-time via websockets. If nil, output
	// is captured and returned in the result.
	Stdout io.Writer

	// Stderr is an optional writer for streaming build stderr output.
	// If set, output is streamed in real-time via websockets. If nil, output
	// is captured and returned in the result.
	Stderr io.Writer

	// Stdin is an optional reader for sending input to the build process.
	// Only used when Interactive is true.
	Stdin io.Reader

	// Interactive enables interactive mode, allowing stdin to be forwarded
	// to the build process via websockets. When true, Terminal should
	// also be set to true for proper PTY support.
	Interactive bool

	// Terminal allocates a pseudo-terminal for the build process.
	// Typically set to true when Interactive is true.
	Terminal bool

	// Width is the initial terminal width (columns) for the PTY.
	// Only used when Interactive and Terminal are true.
	Width int

	// Height is the initial terminal height (rows) for the PTY.
	// Only used when Interactive and Terminal are true.
	Height int
}

// TestOptions holds the options for a test request. Exactly one of
// SourcePath or BuildID must be set.
type TestOptions struct {
	// SourcePath is the local path to the source directory to be tested.
	// The directory will be tar'd and uploaded to the server.
	// Mutually exclusive with BuildID.
	SourcePath string

	// BuildID is the change ID of a completed build whose workspace the
	// tests run in. Mutually exclusive with SourcePath.
	BuildID string

	// Timeout is the optional overall timeout for the operation.
	Timeout time.Duration

	// Stdout is an optional writer for streaming test stdout output.
	// If set, output is streamed in real-time via websockets. If nil, output
	// is captured and returned in the result.
	Stdout io.Writer

	// Stderr is an optional writer for streaming test stderr output.
	// If set, output is streamed in real-time via websockets. If nil, output
	// is captured and returned in the result.
	Stderr io.Writer

	// Stdin is an optional reader for sending input to the test process.
	// Only used when Interactive is true.
	Stdin io.Reader

	// Interactive enables interactive mode, allowing stdin to be forwarded
	// to the test process via websockets. When true, Terminal should
	// also be set to true for proper PTY support.
	Interactive bool

	// Terminal allocates a pseudo-terminal for the test process.
	// Typically set to true when Interactive is true.
	Terminal bool

	// Width is the initial terminal width (columns) for the PTY.
	// Only used when Interactive and Terminal are true.
	Width int

	// Height is the initial terminal height (rows) for the PTY.
	// Only used when Interactive and Terminal are true.
	Height int
}

// BuildTestOptions holds the options for a combined build-then-test
// request. The build's output (its workspace) is the test's input.
type BuildTestOptions struct {
	// SourcePath is the local path to the source directory to be built
	// and tested. The directory will be tar'd and uploaded to the server.
	SourcePath string

	// Timeout is the optional overall timeout for the operation.
	Timeout time.Duration

	// Stdout is an optional writer for streaming build/test stdout output.
	// If set, output is streamed in real-time via websockets. If nil, output
	// is captured and returned in the result.
	Stdout io.Writer

	// Stderr is an optional writer for streaming build/test stderr output.
	// If set, output is streamed in real-time via websockets. If nil, output
	// is captured and returned in the result.
	Stderr io.Writer

	// Stdin is an optional reader for sending input to the build/test
	// processes. Only used when Interactive is true.
	Stdin io.Reader

	// Interactive enables interactive mode, allowing stdin to be forwarded
	// to the build/test processes via websockets. When true, Terminal should
	// also be set to true for proper PTY support.
	Interactive bool

	// Terminal allocates a pseudo-terminal for the build/test processes.
	// Typically set to true when Interactive is true.
	Terminal bool

	// Width is the initial terminal width (columns) for the PTY.
	// Only used when Interactive and Terminal are true.
	Width int

	// Height is the initial terminal height (rows) for the PTY.
	// Only used when Interactive and Terminal are true.
	Height int
}

// BuildResult holds the result of the build step.
type BuildResult struct {
	// ID is the change ID of the build, for chaining tests or downloads.
	ID string `json:"id" yaml:"id"`

	Stdout           string `json:"stdout" yaml:"stdout"`
	Stderr           string `json:"stderr" yaml:"stderr"`
	ExitCode         int    `json:"exit-code" yaml:"exit-code"`
	Retried          bool   `json:"retried,omitempty" yaml:"retried,omitempty"`
	OriginalExitCode int    `json:"original-exit-code,omitempty" yaml:"original-exit-code,omitempty"`
}

// TestResult holds the result of the test step.
type TestResult struct {
	Stdout   string `json:"stdout" yaml:"stdout"`
	Stderr   string `json:"stderr" yaml:"stderr"`
	ExitCode int    `json:"exit-code" yaml:"exit-code"`
}

// BuildTestResult holds the result of a combined build-then-test request.
type BuildTestResult struct {
	Build BuildResult `json:"build" yaml:"build"`
	Test  *TestResult `json:"test,omitempty" yaml:"test,omitempty"`
}

// jobMetadataPayload is the JSON metadata part of a build or test request.
type jobMetadataPayload struct {
	Timeout     string `json:"timeout,omitempty"`
	Interactive bool   `json:"interactive,omitempty"`
	Terminal    bool   `json:"terminal,omitempty"`
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
}

// testRefPayload is the JSON body of a test request referencing a build.
type testRefPayload struct {
	Build string `json:"build"`
}

// Build uploads the source code from SourcePath and builds it with
// snapcraft. The snap artifact remains on the server in the build's
// workspace; use DownloadSnap to fetch it.
func (client *Client) Build(opts *BuildOptions) (*BuildResult, error) {
	result, _, err := client.BuildWithChangeID(opts)
	if err != nil {
		return nil, err
	}
	return result, nil
}

// BuildWithChangeID is like Build but also returns the build's change ID,
// so callers can chain a test against the build's workspace.
func (client *Client) BuildWithChangeID(opts *BuildOptions) (*BuildResult, string, error) {
	tarball, err := createSourceTarball(opts.SourcePath)
	if err != nil {
		return nil, "", fmt.Errorf("cannot create source tarball: %w", err)
	}
	defer os.Remove(tarball.Name())
	defer tarball.Close()

	body, contentType, err := buildJobRequestBody(&jobMetadataPayload{
		Timeout:     durationString(opts.Timeout),
		Interactive: opts.Interactive,
		Terminal:    opts.Terminal,
		Width:       opts.Width,
		Height:      opts.Height,
	}, tarball)
	if err != nil {
		return nil, "", err
	}

	resp, err := client.Requester().Do(context.Background(), &RequestOptions{
		Type:    AsyncRequest,
		Method:  "POST",
		Path:    "/v1/builds",
		Headers: map[string]string{"Content-Type": contentType},
		Body:    bytes.NewReader(body),
	})
	if err != nil {
		return nil, "", err
	}

	if opts.Interactive {
		return nil, "", fmt.Errorf("interactive mode is not supported by Build; use BuildInteractive")
	}

	if opts.Stdout != nil || opts.Stderr != nil {
		result, err := client.streamJobResult(resp.ChangeID, "build", opts.Timeout, opts.Stdout, opts.Stderr)
		if err != nil {
			return nil, "", err
		}
		return result.Build, resp.ChangeID, nil
	}

	result, err := client.waitJobResult(resp.ChangeID, "build", opts.Timeout)
	if err != nil {
		return nil, "", err
	}
	return result.Build, resp.ChangeID, nil
}

// BuildInteractive starts an interactive build session. It returns a
// JobProcess that can be used to send signals, resize the terminal, and
// wait for completion. This is a non-blocking call — the caller should
// set up signal forwarding and then call Wait() on the returned process.
func (client *Client) BuildInteractive(opts *BuildOptions) (*JobProcess, error) {
	tarball, err := createSourceTarball(opts.SourcePath)
	if err != nil {
		return nil, fmt.Errorf("cannot create source tarball: %w", err)
	}
	defer os.Remove(tarball.Name())
	defer tarball.Close()

	body, contentType, err := buildJobRequestBody(&jobMetadataPayload{
		Timeout:     durationString(opts.Timeout),
		Interactive: true,
		Terminal:    opts.Terminal,
		Width:       opts.Width,
		Height:      opts.Height,
	}, tarball)
	if err != nil {
		return nil, err
	}

	resp, err := client.Requester().Do(context.Background(), &RequestOptions{
		Type:    AsyncRequest,
		Method:  "POST",
		Path:    "/v1/builds",
		Headers: map[string]string{"Content-Type": contentType},
		Body:    bytes.NewReader(body),
	})
	if err != nil {
		return nil, err
	}

	return client.jobInteractive(resp.ChangeID, "build", opts)
}

// Test runs spread tests, either against an uploaded source tree
// (SourcePath) or in the workspace of a completed build (BuildID).
func (client *Client) Test(opts *TestOptions) (*TestResult, error) {
	if (opts.SourcePath == "") == (opts.BuildID == "") {
		return nil, fmt.Errorf("must specify exactly one of source path or build ID")
	}

	var resp *RequestResponse
	if opts.BuildID != "" {
		// Test against an existing build's workspace.
		payload, err := json.Marshal(&testRefPayload{Build: opts.BuildID})
		if err != nil {
			return nil, fmt.Errorf("cannot encode request body: %w", err)
		}
		resp, err = client.Requester().Do(context.Background(), &RequestOptions{
			Type:    AsyncRequest,
			Method:  "POST",
			Path:    "/v1/tests",
			Headers: map[string]string{"Content-Type": "application/json"},
			Body:    bytes.NewReader(payload),
		})
		if err != nil {
			return nil, err
		}
	} else {
		tarball, err := createSourceTarball(opts.SourcePath)
		if err != nil {
			return nil, fmt.Errorf("cannot create source tarball: %w", err)
		}
		defer os.Remove(tarball.Name())
		defer tarball.Close()

		body, contentType, err := buildJobRequestBody(&jobMetadataPayload{
			Timeout:     durationString(opts.Timeout),
			Interactive: opts.Interactive,
			Terminal:    opts.Terminal,
			Width:       opts.Width,
			Height:      opts.Height,
		}, tarball)
		if err != nil {
			return nil, err
		}

		resp, err = client.Requester().Do(context.Background(), &RequestOptions{
			Type:    AsyncRequest,
			Method:  "POST",
			Path:    "/v1/tests",
			Headers: map[string]string{"Content-Type": contentType},
			Body:    bytes.NewReader(body),
		})
		if err != nil {
			return nil, err
		}
	}

	if opts.Interactive {
		return nil, fmt.Errorf("interactive mode is not supported by Test; use TestInteractive")
	}

	if opts.Stdout != nil || opts.Stderr != nil {
		result, err := client.streamJobResult(resp.ChangeID, "test", opts.Timeout, opts.Stdout, opts.Stderr)
		if err != nil {
			return nil, err
		}
		return result.Test, nil
	}

	result, err := client.waitJobResult(resp.ChangeID, "test", opts.Timeout)
	if err != nil {
		return nil, err
	}
	return result.Test, nil
}

// TestInteractive starts an interactive test session. It returns a
// JobProcess for signal/resize control and waiting.
func (client *Client) TestInteractive(opts *TestOptions) (*JobProcess, error) {
	if (opts.SourcePath == "") == (opts.BuildID == "") {
		return nil, fmt.Errorf("must specify exactly one of source path or build ID")
	}

	var resp *RequestResponse
	if opts.BuildID != "" {
		payload, err := json.Marshal(&testRefPayload{Build: opts.BuildID})
		if err != nil {
			return nil, fmt.Errorf("cannot encode request body: %w", err)
		}
		resp, err = client.Requester().Do(context.Background(), &RequestOptions{
			Type:    AsyncRequest,
			Method:  "POST",
			Path:    "/v1/tests",
			Headers: map[string]string{"Content-Type": "application/json"},
			Body:    bytes.NewReader(payload),
		})
		if err != nil {
			return nil, err
		}
	} else {
		tarball, err := createSourceTarball(opts.SourcePath)
		if err != nil {
			return nil, fmt.Errorf("cannot create source tarball: %w", err)
		}
		defer os.Remove(tarball.Name())
		defer tarball.Close()

		body, contentType, err := buildJobRequestBody(&jobMetadataPayload{
			Timeout:     durationString(opts.Timeout),
			Interactive: true,
			Terminal:    opts.Terminal,
			Width:       opts.Width,
			Height:      opts.Height,
		}, tarball)
		if err != nil {
			return nil, err
		}

		resp, err = client.Requester().Do(context.Background(), &RequestOptions{
			Type:    AsyncRequest,
			Method:  "POST",
			Path:    "/v1/tests",
			Headers: map[string]string{"Content-Type": contentType},
			Body:    bytes.NewReader(body),
		})
		if err != nil {
			return nil, err
		}
	}

	return client.jobInteractive(resp.ChangeID, "test", opts)
}

// BuildTest uploads the source code from SourcePath, builds it with
// snapcraft, and runs spread tests against the build's workspace. It
// chains the build and test primitives: the build's output is the test's
// input.
func (client *Client) BuildTest(opts *BuildTestOptions) (*BuildTestResult, error) {
	buildOpts := &BuildOptions{
		SourcePath: opts.SourcePath,
		Timeout:     opts.Timeout,
		Stdout:      opts.Stdout,
		Stderr:      opts.Stderr,
		Stdin:       opts.Stdin,
		Interactive: opts.Interactive,
		Terminal:    opts.Terminal,
		Width:       opts.Width,
		Height:      opts.Height,
	}

	// Phase 1: build.
	buildResult, buildChangeID, err := client.BuildWithChangeID(buildOpts)
	if err != nil {
		return nil, err
	}
	if buildResult.ExitCode != 0 {
		return &BuildTestResult{Build: *buildResult}, nil
	}

	// Phase 2: test against the build's workspace.
	testOpts := &TestOptions{
		BuildID: buildChangeID,
		Timeout: opts.Timeout,
		Stdout:  opts.Stdout,
		Stderr:  opts.Stderr,
	}
	testResult, err := client.Test(testOpts)
	if err != nil {
		return nil, err
	}

	return &BuildTestResult{Build: *buildResult, Test: testResult}, nil
}

// DownloadSnap fetches the snap artifact produced by the build with the
// given change ID and writes it to w.
func (client *Client) DownloadSnap(buildID string, w io.Writer) error {
	resp, err := client.Requester().Do(context.Background(), &RequestOptions{
		Type:   RawRequest,
		Method: "GET",
		Path:   "/v1/builds/" + buildID + "/snap",
	})
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("cannot download snap for build %q: unexpected status %d", buildID, resp.StatusCode)
	}

	_, err = io.Copy(w, resp.Body)
	return err
}

// durationString renders a duration for the request metadata, or "" if zero.
func durationString(d time.Duration) string {
	if d == 0 {
		return ""
	}
	return d.String()
}

// buildJobRequestBody builds a multipart request body with a "request"
// JSON metadata part and a "source" tarball part.
func buildJobRequestBody(metadata *jobMetadataPayload, tarball *os.File) (body []byte, contentType string, err error) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)

	part, err := mw.CreatePart(textproto.MIMEHeader{
		"Content-Type":        {"application/json"},
		"Content-Disposition": {`form-data; name="request"`},
	})
	if err != nil {
		return nil, "", fmt.Errorf("cannot encode metadata in request payload: %w", err)
	}
	if err := json.NewEncoder(part).Encode(metadata); err != nil {
		return nil, "", fmt.Errorf("cannot encode metadata: %w", err)
	}

	sourcePart, err := mw.CreatePart(textproto.MIMEHeader{
		"Content-Type":        {"application/gzip"},
		"Content-Disposition": {`form-data; name="source"; filename="source.tar.gz"`},
	})
	if err != nil {
		return nil, "", fmt.Errorf("cannot encode source in request payload: %w", err)
	}

	if _, err := tarball.Seek(0, 0); err != nil {
		return nil, "", fmt.Errorf("cannot seek tarball: %w", err)
	}
	if _, err := io.Copy(sourcePart, tarball); err != nil {
		return nil, "", fmt.Errorf("cannot write source tarball: %w", err)
	}

	mw.Close()
	return buf.Bytes(), mw.FormDataContentType(), nil
}

// JobResult holds the result of a single-task job (build or test).
type JobResult struct {
	Build *BuildResult
	Test  *TestResult
}

// waitJobResult waits for the change to complete and extracts the result
// from the task's api-data.
func (client *Client) waitJobResult(changeID, kind string, timeout time.Duration) (*JobResult, error) {
	waitOpts := &WaitChangeOptions{}
	if timeout != 0 {
		waitOpts.Timeout = timeout + 30*time.Second // extra buffer beyond command timeout
	}
	change, err := client.WaitChange(changeID, waitOpts)
	if err != nil {
		return nil, fmt.Errorf("cannot wait for %s to complete: %w", kind, err)
	}
	if change.Err != "" {
		return nil, errors.New(change.Err)
	}

	return changeToJobResult(change, kind)
}

// streamJobResult connects to the task's websockets, streams output to the
// provided writers, waits for the change to complete, and extracts the
// result.
func (client *Client) streamJobResult(changeID, kind string, timeout time.Duration, stdout, stderr io.Writer) (*JobResult, error) {
	// Poll the change until the task is available, so we can get the task
	// ID and connect to websockets before the task completes.
	var change *Change
	for {
		var err error
		change, err = client.Change(changeID)
		if err != nil {
			return nil, fmt.Errorf("cannot get change %q: %w", changeID, err)
		}
		if len(change.Tasks) > 0 {
			break
		}
		// Brief pause before polling again.
		time.Sleep(100 * time.Millisecond)
	}

	taskID := change.Tasks[0].ID

	// Connect to the task's websockets immediately; with one task per
	// change, the execution is registered as soon as the task starts.
	var writesDone []chan bool
	stdoutDone, stderrDone := client.streamTaskOutput(taskID, stdout, stderr)
	if stdoutDone != nil {
		writesDone = append(writesDone, stdoutDone)
	}
	if stderrDone != nil {
		writesDone = append(writesDone, stderrDone)
	}

	// Wait for the change to complete.
	waitOpts := &WaitChangeOptions{}
	if timeout != 0 {
		waitOpts.Timeout = timeout + 30*time.Second
	}
	change, err := client.WaitChange(changeID, waitOpts)
	if err != nil {
		return nil, fmt.Errorf("cannot wait for %s to complete: %w", kind, err)
	}
	if change.Err != "" {
		return nil, errors.New(change.Err)
	}

	// Wait for all streaming output to be flushed.
	for _, done := range writesDone {
		<-done
	}

	return changeToJobResult(change, kind)
}

// changeToJobResult extracts the job result from a completed change.
func changeToJobResult(change *Change, kind string) (*JobResult, error) {
	result := &JobResult{}
	for _, task := range change.Tasks {
		switch task.Kind {
		case "build":
			result.Build = &BuildResult{
				ID:               change.ID,
				Stdout:           taskGetString(task, "stdout"),
				Stderr:           taskGetString(task, "stderr"),
				ExitCode:         taskGetInt(task, "exit-code"),
				Retried:          taskGetBool(task, "retried"),
				OriginalExitCode: taskGetInt(task, "original-exit-code"),
			}
		case "test":
			result.Test = &TestResult{
				Stdout:   taskGetString(task, "stdout"),
				Stderr:   taskGetString(task, "stderr"),
				ExitCode: taskGetInt(task, "exit-code"),
			}
		}
	}
	if kind == "build" && result.Build == nil {
		return nil, fmt.Errorf("change %q has no build task", change.ID)
	}
	if kind == "test" && result.Test == nil {
		return nil, fmt.Errorf("change %q has no test task", change.ID)
	}
	return result, nil
}

// streamTaskOutput connects to the stdout and stderr websockets for a task
// and streams output to the provided writers. Returns channels that are
// closed when streaming is done for each websocket.
func (client *Client) streamTaskOutput(taskID string, stdout, stderr io.Writer) (stdoutDone, stderrDone chan bool) {
	if stdout != nil {
		stdoutConn, err := client.getTaskWebsocket(taskID, "stdout")
		if err == nil {
			stdoutDone = wsutil.WebsocketRecvStream(stdout, stdoutConn)
			go func() {
				<-stdoutDone
				_ = stdoutConn.Close()
			}()
		}
	}

	if stderr != nil {
		stderrConn, err := client.getTaskWebsocket(taskID, "stderr")
		if err == nil {
			stderrDone = wsutil.WebsocketRecvStream(stderr, stderrConn)
			go func() {
				<-stderrDone
				_ = stderrConn.Close()
			}()
		}
	}

	return stdoutDone, stderrDone
}

// JobProcess represents a running interactive job (build or test).
// Use Wait to wait for it to finish.
type JobProcess struct {
	changeID    string
	client      *Client
	timeout     time.Duration
	writesDone  chan struct{}
	controlMu   sync.Mutex
	controlConn clientWebsocket
	stdinDone   chan bool // only used by tests
}

// jobCommand represents a command sent over the control websocket.
type jobCommand struct {
	Command string          `json:"command"`
	Signal  *jobSignalArgs  `json:"signal,omitempty"`
	Resize  *jobResizeArgs  `json:"resize,omitempty"`
}

type jobSignalArgs struct {
	Name string `json:"name"`
}

type jobResizeArgs struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// SendSignal sends a signal to the running job process.
func (p *JobProcess) SendSignal(signal string) error {
	p.controlMu.Lock()
	conn := p.controlConn
	p.controlMu.Unlock()
	if conn == nil {
		return fmt.Errorf("no control websocket connection")
	}
	msg := jobCommand{
		Command: "signal",
		Signal: &jobSignalArgs{
			Name: signal,
		},
	}
	return conn.WriteJSON(msg)
}

// SendResize sends a terminal resize message to the running process.
func (p *JobProcess) SendResize(width, height int) error {
	p.controlMu.Lock()
	conn := p.controlConn
	p.controlMu.Unlock()
	if conn == nil {
		return fmt.Errorf("no control websocket connection")
	}
	msg := jobCommand{
		Command: "resize",
		Resize: &jobResizeArgs{
			Width:  width,
			Height: height,
		},
	}
	return conn.WriteJSON(msg)
}

// Wait waits for the job process to finish and returns the result.
func (p *JobProcess) Wait() (*JobResult, error) {
	waitOpts := &WaitChangeOptions{}
	if p.timeout != 0 {
		waitOpts.Timeout = p.timeout + 30*time.Second
	}
	change, err := p.client.WaitChange(p.changeID, waitOpts)
	if err != nil {
		return nil, fmt.Errorf("cannot wait for job to complete: %w", err)
	}
	if change.Err != "" {
		return nil, errors.New(change.Err)
	}

	// Wait for any remaining I/O to be flushed.
	<-p.writesDone

	return changeToJobResult(change, "")
}

// WaitStdinDone waits for the stdin forwarding to finish. This is useful
// for tests to ensure all stdin has been sent before checking results.
func (p *JobProcess) WaitStdinDone() {
	if p.stdinDone != nil {
		<-p.stdinDone
	}
}

// jobInteractive handles the interactive case where the user wants to send
// stdin to the job process. It connects to the stdio and control
// websockets for the task.
func (client *Client) jobInteractive(changeID, kind string, opts interface {
	getStdin() io.Reader
	getStdout() io.Writer
	getStderr() io.Writer
	getTimeout() time.Duration
}) (*JobProcess, error) {
	// Poll the change until the task is available.
	var change *Change
	for {
		var err error
		change, err = client.Change(changeID)
		if err != nil {
			return nil, fmt.Errorf("cannot get change %q: %w", changeID, err)
		}
		if len(change.Tasks) > 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	taskID := change.Tasks[0].ID

	stdin := opts.getStdin()
	if stdin == nil {
		stdin = bytes.NewReader(nil)
	}
	stdout := opts.getStdout()
	if stdout == nil {
		stdout = io.Discard
	}

	// writesDone is closed when ALL I/O is complete.
	writesDone := make(chan struct{})
	var wgIO sync.WaitGroup

	process := &JobProcess{
		changeID:   changeID,
		client:     client,
		timeout:    opts.getTimeout(),
		writesDone: writesDone,
	}

	// Connect to the control websocket.
	controlConn, err := client.getTaskWebsocket(taskID, "control")
	if err != nil {
		return nil, fmt.Errorf("cannot connect to control websocket: %w", err)
	}
	process.controlMu.Lock()
	process.controlConn = controlConn
	process.controlMu.Unlock()

	// Connect to the stdio websocket (bidirectional).
	stdioConn, err := client.getTaskWebsocket(taskID, "stdio")
	if err != nil {
		return nil, fmt.Errorf("cannot connect to stdio websocket: %w", err)
	}

	// Forward stdin to the stdio websocket.
	stdinDone := wsutil.WebsocketSendStream(stdioConn, stdin, -1)
	process.stdinDone = stdinDone

	// Receive stdout from the stdio websocket.
	stdoutDone := wsutil.WebsocketRecvStream(stdout, stdioConn)

	// Connect to the stderr websocket if needed.
	var stderrDone chan bool
	var stderrConn clientWebsocket
	if opts.getStderr() != nil {
		stderrConn, err = client.getTaskWebsocket(taskID, "stderr")
		if err == nil {
			stderrDone = wsutil.WebsocketRecvStream(opts.getStderr(), stderrConn)
		}
	}

	// Track I/O completion.
	wgIO.Add(1)
	go func() {
		defer wgIO.Done()
		<-stdinDone
		<-stdoutDone
		if stderrDone != nil {
			<-stderrDone
		}
		_ = stdioConn.Close()
		if stderrConn != nil {
			_ = stderrConn.Close()
		}
		// Close the control websocket after I/O is done.
		process.controlMu.Lock()
		conn := process.controlConn
		process.controlConn = nil
		process.controlMu.Unlock()
		if conn != nil {
			_ = conn.Close()
		}
	}()

	// Close writesDone when all I/O goroutines are done.
	go func() {
		wgIO.Wait()
		close(writesDone)
	}()

	return process, nil
}

// getStdin/getStdout/getStderr/getTimeout let jobInteractive work with
// both BuildOptions and TestOptions without duplication.

func (o *BuildOptions) getStdin() io.Reader       { return o.Stdin }
func (o *BuildOptions) getStdout() io.Writer      { return o.Stdout }
func (o *BuildOptions) getStderr() io.Writer      { return o.Stderr }
func (o *BuildOptions) getTimeout() time.Duration { return o.Timeout }

func (o *TestOptions) getStdin() io.Reader       { return o.Stdin }
func (o *TestOptions) getStdout() io.Writer      { return o.Stdout }
func (o *TestOptions) getStderr() io.Writer      { return o.Stderr }
func (o *TestOptions) getTimeout() time.Duration { return o.Timeout }

// taskGetString extracts a string value from a task's data, returning "" if not found.
func taskGetString(task *Task, key string) string {
	var s string
	if err := task.Get(key, &s); err != nil {
		return ""
	}
	return s
}

// taskGetInt extracts an int value from a task's data, returning 0 if not found.
func taskGetInt(task *Task, key string) int {
	var n int
	if err := task.Get(key, &n); err != nil {
		return 0
	}
	return n
}

// taskGetBool extracts a bool value from a task's data, returning false if not found.
func taskGetBool(task *Task, key string) bool {
	var b bool
	if err := task.Get(key, &b); err != nil {
		return false
	}
	return b
}

// createSourceTarball creates a gzipped tar archive of the given directory
// and returns a File pointing to the temporary tarball.
func createSourceTarball(sourcePath string) (*os.File, error) {
	info, err := os.Stat(sourcePath)
	if err != nil {
		return nil, fmt.Errorf("cannot stat source path: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("source path %q is not a directory", sourcePath)
	}

	tmpFile, err := os.CreateTemp("", "devserver-source-*.tar.gz")
	if err != nil {
		return nil, fmt.Errorf("cannot create temp file: %w", err)
	}

	gzw := gzip.NewWriter(tmpFile)
	tw := tar.NewWriter(gzw)

	err = filepath.Walk(sourcePath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		// Calculate the relative path within the tarball.
		relPath, err := filepath.Rel(sourcePath, path)
		if err != nil {
			return err
		}
		// Skip the root directory itself.
		if relPath == "." {
			return nil
		}

		header, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		header.Name = relPath

		if err := tw.WriteHeader(header); err != nil {
			return fmt.Errorf("cannot write tar header for %q: %w", relPath, err)
		}

		if info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil
		}

		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()

		if _, err := io.Copy(tw, f); err != nil {
			return fmt.Errorf("cannot write file %q to tarball: %w", relPath, err)
		}
		return nil
	})
	if err != nil {
		tmpFile.Close()
		os.Remove(tmpFile.Name())
		return nil, fmt.Errorf("cannot walk source directory: %w", err)
	}

	if err := tw.Close(); err != nil {
		tmpFile.Close()
		os.Remove(tmpFile.Name())
		return nil, fmt.Errorf("cannot close tar writer: %w", err)
	}
	if err := gzw.Close(); err != nil {
		tmpFile.Close()
		os.Remove(tmpFile.Name())
		return nil, fmt.Errorf("cannot close gzip writer: %w", err)
	}

	return tmpFile, nil
}
