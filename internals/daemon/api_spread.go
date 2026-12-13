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

package daemon

import (
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/holmanb/devserver/internals/logger"
	"github.com/holmanb/devserver/internals/overlord/buildteststate"
	"github.com/holmanb/devserver/internals/overlord/state"
)

// minBoundaryLength is the minimum length of a multipart boundary, per
// RFC 2046.
const minBoundaryLength = 32

// jobMetadata is the JSON metadata part of a build or test request.
type jobMetadata struct {
	SourcePath  string `json:"source-path,omitempty"`
	Timeout     string `json:"timeout,omitempty"`
	Interactive bool   `json:"interactive,omitempty"`
	Terminal    bool   `json:"terminal,omitempty"`
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
}

// testRefMetadata is the JSON body of a test request that references an
// existing build instead of uploading source.
type testRefMetadata struct {
	Build string `json:"build"`
}

// readMultipartJobRequest parses a multipart/form-data request carrying a
// "request" JSON part and a "source" tarball part. It returns the decoded
// metadata and the path of the saved tarball; the caller owns the tarball
// file and must remove it on error paths.
func readMultipartJobRequest(c *Command, req *http.Request, user *UserState, jobName string) (metadata jobMetadata, tarballPath string, rsp Response) {
	contentType := req.Header.Get("Content-Type")
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return metadata, "", BadRequest("invalid Content-Type %q: %v", contentType, err)
	}
	if mediaType != "multipart/form-data" {
		return metadata, "", BadRequest("must use multipart/form-data content type, got %q", mediaType)
	}

	boundary := params["boundary"]
	if len(boundary) < minBoundaryLength {
		return metadata, "", BadRequest("invalid boundary %q", boundary)
	}

	// Read the metadata part.
	mr := multipart.NewReader(req.Body, boundary)
	part, err := mr.NextPart()
	if err != nil {
		return metadata, "", BadRequest("cannot read request metadata: %v", err)
	}
	if part.FormName() != "request" {
		return metadata, "", BadRequest(`metadata field name must be "request", got %q`, part.FormName())
	}

	if err := json.NewDecoder(part).Decode(&metadata); err != nil {
		return metadata, "", BadRequest("cannot decode request metadata: %v", err)
	}

	// Read the source tarball part.
	part, err = mr.NextPart()
	if err != nil {
		return metadata, "", BadRequest("cannot read source tarball: %v", err)
	}
	if part.FormName() != "source" {
		return metadata, "", BadRequest(`field name must be "source", got %q`, part.FormName())
	}

	// Save the tarball to a temporary file.
	buildTestDir := c.d.options.Dir
	tempDir := filepath.Join(buildTestDir, "build-test")
	err = os.MkdirAll(tempDir, 0o755)
	if err != nil {
		return metadata, "", ServerError("cannot create temp directory: %v", err)
	}

	tarballFile, err := os.CreateTemp(tempDir, "source-*.tar.gz")
	if err != nil {
		return metadata, "", ServerError("cannot create temp file: %v", err)
	}
	tarballPath = tarballFile.Name()

	_, err = io.Copy(tarballFile, part)
	tarballFile.Close()
	if err != nil {
		os.Remove(tarballPath)
		return metadata, "", ServerError("cannot save source tarball: %v", err)
	}

	logger.SecurityWarn(logger.SecurityAuthzAdmin, userString(user)+","+jobName, jobName+" request received")

	return metadata, tarballPath, nil
}

func v1PostSnapcraft(c *Command, req *http.Request, user *UserState) Response {
	metadata, tarballPath, rsp := readMultipartJobRequest(c, req, user, "snapcraft")
	if rsp != nil {
		return rsp
	}

	timeout, err := parseOptionalDuration(metadata.Timeout)
	if err != nil {
		os.Remove(tarballPath)
		return BadRequest("invalid timeout: %v", err)
	}

	// Create the snapcraft task.
	st := c.d.overlord.State()
	st.Lock()
	defer st.Unlock()

	args := &buildteststate.SnapcraftArgs{
		SourceTarball: tarballPath,
		Timeout:       timeout,
		Interactive:   metadata.Interactive,
		Terminal:      metadata.Terminal,
		Width:         metadata.Width,
		Height:        metadata.Height,
	}

	ts, err := buildteststate.Snapcraft(st, args)
	if err != nil {
		os.Remove(tarballPath)
		return ServerError("cannot create snapcraft tasks: %v", err)
	}

	change := st.NewChange("snapcraft", "Build source with snapcraft")
	change.AddAll(ts)

	stateEnsureBefore(st, 0) // start it right away

	return AsyncResponse(nil, change.ID())
}

func v1PostSpread(c *Command, req *http.Request, user *UserState) Response {
	contentType := req.Header.Get("Content-Type")
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return BadRequest("invalid Content-Type %q: %v", contentType, err)
	}

	st := c.d.overlord.State()

	switch mediaType {
	case "application/json":
		// Spread against an existing snapcraft run's workspace.
		var ref testRefMetadata
		if err := json.NewDecoder(req.Body).Decode(&ref); err != nil {
			return BadRequest("cannot decode request body: %v", err)
		}
		if ref.Build == "" {
			return BadRequest(`must specify "build" in request body`)
		}

		st.Lock()
		defer st.Unlock()

		buildChange := st.Change(ref.Build)
		if buildChange == nil {
			return NotFound("cannot find snapcraft %q", ref.Build)
		}
		if buildChange.Kind() != "snapcraft" {
			return BadRequest("change %q is not a snapcraft run", ref.Build)
		}
		if buildChange.Status() != state.DoneStatus {
			return Conflict("snapcraft %q is not done (status: %s)", ref.Build, buildChange.Status())
		}

		args := &buildteststate.SpreadArgs{SnapcraftID: ref.Build}
		return createSpreadChange(st, args)

	case "multipart/form-data":
		// Spread against an uploaded source tree.
		metadata, tarballPath, rsp := readMultipartJobRequest(c, req, user, "spread")
		if rsp != nil {
			return rsp
		}

		timeout, err := parseOptionalDuration(metadata.Timeout)
		if err != nil {
			os.Remove(tarballPath)
			return BadRequest("invalid timeout: %v", err)
		}

		st.Lock()
		defer st.Unlock()

		args := &buildteststate.SpreadArgs{
			SourceTarball: tarballPath,
			Timeout:       timeout,
			Interactive:   metadata.Interactive,
			Terminal:      metadata.Terminal,
			Width:         metadata.Width,
			Height:        metadata.Height,
		}
		return createSpreadChange(st, args)

	default:
		return BadRequest("must use multipart/form-data or application/json content type, got %q", mediaType)
	}
}

// createSpreadChange creates the spread task and change, and returns the
// async response. The state must be locked by the caller.
func createSpreadChange(st *state.State, args *buildteststate.SpreadArgs) Response {
	ts, err := buildteststate.Spread(st, args)
	if err != nil {
		if args.SourceTarball != "" {
			os.Remove(args.SourceTarball)
		}
		return ServerError("cannot create spread tasks: %v", err)
	}

	change := st.NewChange("spread", "Run spread tests")
	change.AddAll(ts)

	stateEnsureBefore(st, 0) // start it right away

	return AsyncResponse(nil, change.ID())
}

// v1GetSnapcraftSnap serves the snap artifact produced by a completed
// snapcraft run.
func v1GetSnapcraftSnap(c *Command, r *http.Request, _ *UserState) Response {
	vars := muxVars(r)
	snapcraftID := vars["id"]

	st := c.d.overlord.State()
	st.Lock()
	defer st.Unlock()

	change := st.Change(snapcraftID)
	if change == nil {
		return NotFound("cannot find snapcraft %q", snapcraftID)
	}
	if change.Kind() != "snapcraft" {
		return BadRequest("change %q is not a snapcraft run", snapcraftID)
	}

	// Find the snapcraft task and its snap artifact.
	var snapPath string
	for _, task := range change.Tasks() {
		if task.Kind() != buildteststate.SnapcraftTaskKind {
			continue
		}
		var data map[string]any
		if task.Get("api-data", &data) != nil {
			continue
		}
		if p, ok := data["snap-path"].(string); ok {
			snapPath = p
		}
	}
	if snapPath == "" {
		return NotFound("snapcraft %q has no snap artifact", snapcraftID)
	}

	f, err := os.Open(snapPath)
	if err != nil {
		return NotFound("cannot open snap artifact for snapcraft %q: %v", snapcraftID, err)
	}

	return snapFileResponse{f: f, name: filepath.Base(snapPath)}
}

// snapFileResponse serves a snap artifact file, supporting range requests
// via http.ServeContent. The file is closed after serving.
type snapFileResponse struct {
	f    *os.File
	name string
}

func (fr snapFileResponse) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	defer fr.f.Close()
	w.Header().Add("Content-Disposition", fmt.Sprintf("attachment; filename=%s", fr.name))
	http.ServeContent(w, r, fr.name, time.Now(), fr.f)
}
